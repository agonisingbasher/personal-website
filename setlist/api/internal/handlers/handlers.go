package handlers

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"setlist/api/internal/models"
	"setlist/api/internal/sse"
	"setlist/api/internal/store"
)

type API struct {
	Store        *store.Store
	Hub          *sse.Hub
	AdminToken   string
	CookieSecure bool
	PublicOrigin string
}

func New(st *store.Store, hub *sse.Hub, adminToken string, cookieSecure bool, publicOrigin string) *API {
	return &API{Store: st, Hub: hub, AdminToken: adminToken, CookieSecure: cookieSecure, PublicOrigin: strings.TrimRight(publicOrigin, "/")}
}

func jsonResponse(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func failure(w http.ResponseWriter, status int, msg string) {
	jsonResponse(w, status, map[string]string{"error": msg})
}
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("extra JSON")
		}
		return err
	}
	return nil
}

func (a *API) Router() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := contextTimeout(r, 2*time.Second)
		defer cancel()
		if err := a.Store.DB.PingContext(ctx); err != nil {
			failure(w, 503, "database unavailable")
			return
		}
		jsonResponse(w, 200, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /shows", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		v, err := a.Store.ListFiltered(r.Context(), q.Get("genre"), q.Get("city"), q.Get("status"), q.Get("sort"))
		if err != nil {
			failure(w, 500, "could not load shows")
			return
		}
		jsonResponse(w, 200, v)
	})
	mux.HandleFunc("GET /shows/{id}", func(w http.ResponseWriter, r *http.Request) {
		v, err := a.Store.GetShow(r.Context(), r.PathValue("id"))
		if err != nil {
			storeError(w, err)
			return
		}
		jsonResponse(w, 200, v)
	})
	mux.HandleFunc("POST /shows/{id}/vote", a.vote)
	mux.HandleFunc("POST /shows/{id}/checkin", a.checkin)
	mux.HandleFunc("GET /shows/{id}/live", a.live)
	mux.HandleFunc("GET /shows/{id}/timeline", func(w http.ResponseWriter, r *http.Request) {
		v, err := a.Store.Timeline(r.Context(), r.PathValue("id"))
		if err != nil {
			storeError(w, err)
			return
		}
		jsonResponse(w, 200, v)
	})
	mux.HandleFunc("GET /ranking", func(w http.ResponseWriter, r *http.Request) {
		v, err := a.Store.Ranking(r.Context())
		if err != nil {
			failure(w, 500, "could not load ranking")
			return
		}
		jsonResponse(w, 200, v)
	})
	mux.HandleFunc("GET /activity", func(w http.ResponseWriter, r *http.Request) {
		v, err := a.Store.Activity(r.Context())
		if err != nil {
			failure(w, 500, "could not load activity")
			return
		}
		jsonResponse(w, 200, v)
	})
	mux.HandleFunc("GET /stats", func(w http.ResponseWriter, r *http.Request) {
		v, err := a.Store.Stats(r.Context())
		if err != nil {
			failure(w, 500, "could not load statistics")
			return
		}
		jsonResponse(w, 200, v)
	})
	mux.HandleFunc("GET /admin/simulator", func(w http.ResponseWriter, r *http.Request) {
		if !a.authorized(w, r) {
			return
		}
		v, err := a.Store.SimulatorConfig(r.Context())
		if err != nil {
			failure(w, 500, "could not load simulator settings")
			return
		}
		jsonResponse(w, 200, v)
	})
	mux.HandleFunc("PUT /admin/simulator", a.updateSimulator)
	mux.HandleFunc("DELETE /admin/simulator/votes", a.clearSimulated)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimRight(r.Header.Get("Origin"), "/")
		if origin != "" && a.PublicOrigin != "" && origin == a.PublicOrigin {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Add("Vary", "Origin")
		}
		if r.Method == http.MethodOptions {
			if origin != "" && a.PublicOrigin != "" && origin != a.PublicOrigin {
				failure(w, 403, "origin not allowed")
				return
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Last-Event-ID")
			w.WriteHeader(204)
			return
		}
		if origin != "" && a.PublicOrigin != "" && origin != a.PublicOrigin && r.Method != "GET" {
			failure(w, 403, "origin not allowed")
			return
		}
		log.Printf("%s %s", r.Method, r.URL.Path)
		mux.ServeHTTP(w, r)
	})
}

func contextTimeout(r *http.Request, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), d)
}

func (a *API) session(w http.ResponseWriter, r *http.Request) (string, bool) {
	var token string
	if c, err := r.Cookie("setlist_session"); err == nil {
		token = c.Value
	}
	id, value, created, err := a.Store.EnsureSession(r.Context(), token)
	if err != nil {
		log.Printf("create guest session: %v", err)
		failure(w, 503, "session service unavailable")
		return "", false
	}
	if created {
		http.SetCookie(w, &http.Cookie{Name: "setlist_session", Value: value, Path: "/", Expires: time.Now().Add(30 * 24 * time.Hour), MaxAge: 30 * 24 * 60 * 60, HttpOnly: true, Secure: a.CookieSecure, SameSite: http.SameSiteLaxMode})
	}
	return id, true
}

func (a *API) vote(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SongID string `json:"songId"`
	}
	if err := decode(w, r, &body); err != nil || strings.TrimSpace(body.SongID) == "" {
		failure(w, 400, "invalid songId")
		return
	}
	sessionID, ok := a.session(w, r)
	if !ok {
		return
	}
	show, err := a.Store.CastVote(r.Context(), r.PathValue("id"), strings.TrimSpace(body.SongID), models.VoteIdentity{SessionID: sessionID, Source: "real"})
	if err != nil {
		storeError(w, err)
		return
	}
	jsonResponse(w, 200, show)
}

func (a *API) checkin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Vibe        string `json:"vibe"`
		DisplayName string `json:"displayName"`
		ShareName   bool   `json:"shareName"`
	}
	if err := decode(w, r, &body); err != nil {
		failure(w, 400, "invalid check-in")
		return
	}
	sessionID, ok := a.session(w, r)
	if !ok {
		return
	}
	id, err := a.Store.Checkin(r.Context(), r.PathValue("id"), body.Vibe, body.DisplayName, body.ShareName, models.VoteIdentity{SessionID: sessionID, Source: "real"})
	if err != nil {
		storeError(w, err)
		return
	}
	jsonResponse(w, 201, map[string]string{"id": id, "message": "check-in recorded"})
}

func (a *API) live(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("id")
	eventID, _, err := a.Store.Watermark(r.Context(), slug)
	if err != nil {
		storeError(w, err)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		failure(w, 500, "stream unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	client, unsubscribe := a.Hub.Subscribe(eventID)
	defer unsubscribe()
	eventID, watermark, show, err := a.Store.LiveSnapshot(r.Context(), slug)
	if err != nil {
		storeError(w, err)
		return
	}
	lastID, _ := strconv.ParseInt(r.Header.Get("Last-Event-ID"), 10, 64)
	if lastID < 0 {
		lastID = 0
	}
	write := func(v models.Activity) error {
		b, e := json.Marshal(v)
		if e != nil {
			return e
		}
		if v.ID > 0 {
			if _, e = fmt.Fprintf(w, "id: %d\n", v.ID); e != nil {
				return e
			}
		}
		if _, e = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", v.Kind, b); e != nil {
			return e
		}
		flusher.Flush()
		return nil
	}
	if lastID == 0 {
		snapshot, _ := json.Marshal(map[string]any{"show": show, "source": "snapshot"})
		if err = write(models.Activity{ID: watermark, EventID: eventID, Kind: "ranking.snapshot", Source: "snapshot", Payload: snapshot, CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
			return
		}
		lastID = watermark
	} else {
		count, e := a.Store.CountActivityAfter(r.Context(), eventID, lastID)
		if e != nil {
			return
		}
		if count > 5000 {
			snapshot, _ := json.Marshal(map[string]any{"show": show, "source": "recovered"})
			if err = write(models.Activity{ID: watermark, EventID: eventID, Kind: "ranking.snapshot", Source: "recovered", Payload: snapshot, CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
				return
			}
			lastID = watermark
		} else {
			for lastID < watermark {
				batch, e := a.Store.ActivityAfter(r.Context(), eventID, lastID, watermark, 500)
				if e != nil {
					return
				}
				if len(batch) == 0 {
					break
				}
				for _, item := range batch {
					if err = write(item); err != nil {
						return
					}
					lastID = item.ID
				}
				if len(batch) < 500 {
					break
				}
			}
			snapshot, _ := json.Marshal(map[string]any{"show": show, "source": "recovered"})
			if err = write(models.Activity{ID: watermark, EventID: eventID, Kind: "ranking.snapshot", Source: "recovered", Payload: snapshot, CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
				return
			}
			lastID = watermark
		}
	}
	if lastID > watermark {
		lastID = watermark
	}
	poll := time.NewTicker(2 * time.Second)
	defer poll.Stop()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case _, open := <-client:
			if !open {
				return
			}
		case <-poll.C:
		case <-heartbeat.C:
			if _, err = fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
		_, high, e := a.Store.Watermark(r.Context(), slug)
		if e != nil {
			return
		}
		for lastID < high {
			batch, e := a.Store.ActivityAfter(r.Context(), eventID, lastID, high, 500)
			if e != nil {
				return
			}
			if len(batch) == 0 {
				break
			}
			for _, item := range batch {
				if err = write(item); err != nil {
					return
				}
				lastID = item.ID
			}
			if len(batch) < 500 {
				break
			}
		}
	}
}

func (a *API) authorized(w http.ResponseWriter, r *http.Request) bool {
	if a.AdminToken == "" {
		failure(w, 503, "simulator control is disabled")
		return false
	}
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if len(got) != len(a.AdminToken) || subtle.ConstantTimeCompare([]byte(got), []byte(a.AdminToken)) != 1 {
		failure(w, 401, "unauthorized")
		return false
	}
	return true
}
func (a *API) updateSimulator(w http.ResponseWriter, r *http.Request) {
	if !a.authorized(w, r) {
		return
	}
	var c models.SimulatorConfig
	if err := decode(w, r, &c); err != nil {
		failure(w, 400, "invalid simulator configuration")
		return
	}
	if err := a.Store.SaveSimulatorConfig(r.Context(), c); err != nil {
		if errors.Is(err, store.ErrInvalid) {
			failure(w, 400, "invalid simulator configuration")
		} else {
			failure(w, 500, "could not save simulator configuration")
		}
		return
	}
	jsonResponse(w, 200, c)
}
func (a *API) clearSimulated(w http.ResponseWriter, r *http.Request) {
	if !a.authorized(w, r) {
		return
	}
	n, err := a.Store.ClearSimulated(r.Context())
	if err != nil {
		failure(w, 500, "could not clear simulated records")
		return
	}
	jsonResponse(w, 200, map[string]int64{"deletedSimulatedVotes": n})
}

func storeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		failure(w, 404, "not found")
	case errors.Is(err, store.ErrRateLimit):
		w.Header().Set("Retry-After", "3600")
		failure(w, 429, "check-in cooldown is active")
	case errors.Is(err, store.ErrVoteLimit):
		failure(w, 409, "vote limit reached")
	case errors.Is(err, store.ErrSimulatorQuota):
		failure(w, 429, "simulator hourly limit reached")
	case errors.Is(err, store.ErrVoteClosed), errors.Is(err, store.ErrSimulatorDisabled):
		failure(w, 409, "voting or check-in is closed")
	case errors.Is(err, store.ErrInvalid):
		failure(w, 400, "invalid input")
	default:
		log.Printf("api request failed: %v", err)
		failure(w, 500, "internal server error")
	}
}
