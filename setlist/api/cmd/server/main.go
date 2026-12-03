package main

import (
	"context"
	"database/sql"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"setlist/api/internal/handlers"
	"setlist/api/internal/migrations"
	"setlist/api/internal/simulator"
	"setlist/api/internal/sse"
	"setlist/api/internal/store"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is required")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	startup, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err = db.PingContext(startup); err != nil {
		log.Fatalf("connect PostgreSQL: %v", err)
	}
	if err = migrations.Apply(startup, db); err != nil {
		log.Fatalf("apply migrations: %v", err)
	}
	st := store.New(db)
	hub := sse.New()
	simEnabled := strings.EqualFold(os.Getenv("SIMULATOR_ENABLED"), "true")
	adminToken := os.Getenv("SIMULATOR_ADMIN_TOKEN")
	if simEnabled && adminToken == "" {
		log.Fatal("SIMULATOR_ADMIN_TOKEN is required when SIMULATOR_ENABLED=true")
	}
	api := handlers.New(st, hub, adminToken, strings.EqualFold(os.Getenv("COOKIE_SECURE"), "true"), os.Getenv("PUBLIC_ORIGIN"))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go simulator.New(st, simEnabled).Run(ctx)
	go dispatchOutbox(ctx, st, hub)
	go prune(ctx, st)
	srv := &http.Server{Addr: ":8080", Handler: api.Router(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		log.Printf("SETLIST API listening on :8080")
		if e := srv.ListenAndServe(); e != nil && e != http.ErrServerClosed {
			log.Printf("server error: %v", e)
			stop()
		}
	}()
	<-ctx.Done()
	shutdown, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	if err = srv.Shutdown(shutdown); err != nil {
		log.Printf("shutdown: %v", err)
	}
}

func dispatchOutbox(ctx context.Context, st *store.Store, hub *sse.Hub) {
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			items, err := st.ClaimOutbox(ctx, 100)
			if err != nil {
				if ctx.Err() == nil {
					log.Printf("outbox: %v", err)
				}
				continue
			}
			for _, item := range items {
				hub.Publish(item.EventID)
			}
		}
	}
}

func prune(ctx context.Context, st *store.Store) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := st.PruneExpired(ctx); err != nil {
				log.Printf("retention cleanup: %v", err)
			}
		}
	}
}
