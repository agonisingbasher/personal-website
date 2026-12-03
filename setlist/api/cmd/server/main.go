package main

import (
	"context"
	"database/sql"
	"log"
	"net/url"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"setlist/api/internal/auth"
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
	if adminEmail := strings.TrimSpace(os.Getenv("BOOTSTRAP_ADMIN_EMAIL")); adminEmail != "" {
		if err := st.PromoteAdminEmail(startup, adminEmail); err != nil {
			log.Printf("bootstrap admin not promoted (account must already be verified): %v", err)
		}
	}
	hub := sse.New()
	simEnabled := strings.EqualFold(os.Getenv("SIMULATOR_ENABLED"), "true")
	adminToken := os.Getenv("SIMULATOR_ADMIN_TOKEN")
	if simEnabled && adminToken == "" {
		log.Fatal("SIMULATOR_ADMIN_TOKEN is required when SIMULATOR_ENABLED=true")
	}
	publicOrigin := os.Getenv("PUBLIC_ORIGIN")
	secureCookie := strings.EqualFold(os.Getenv("COOKIE_SECURE"), "true")
	webBaseURL := os.Getenv("WEB_BASE_URL")
	if webBaseURL == "" {
		webBaseURL = publicOrigin
	}
	if strings.EqualFold(os.Getenv("APP_ENV"), "production") && (!secureCookie || !validHTTPSOrigin(publicOrigin) || !validHTTPSBase(webBaseURL) || os.Getenv("SMTP_HOST") == "" || os.Getenv("SMTP_FROM") == "" || !strings.EqualFold(os.Getenv("SMTP_REQUIRE_TLS"), "true")) {
		log.Fatal("production requires COOKIE_SECURE=true, PUBLIC_ORIGIN, WEB_BASE_URL, SMTP_HOST, SMTP_FROM and SMTP_REQUIRE_TLS=true")
	}
	api := handlers.New(st, hub, adminToken, secureCookie, publicOrigin)
	api.SimulatorAllowed = simEnabled
	var mailer auth.Mailer
	if host := os.Getenv("SMTP_HOST"); host != "" {
		mailer = auth.SMTPMailer{Config: auth.SMTPConfig{Host: host, Port: os.Getenv("SMTP_PORT"), Username: os.Getenv("SMTP_USERNAME"), Password: os.Getenv("SMTP_PASSWORD"), From: os.Getenv("SMTP_FROM"), RequireTLS: strings.EqualFold(os.Getenv("SMTP_REQUIRE_TLS"), "true")}}
	}
	api.Auth = auth.New(st, mailer, webBaseURL)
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

func validHTTPSOrigin(value string) bool {
	u, err := url.Parse(value)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && (u.Path == "" || u.Path == "/") && u.RawQuery == "" && u.Fragment == ""
}

func validHTTPSBase(value string) bool {
	u, err := url.Parse(value)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == ""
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
