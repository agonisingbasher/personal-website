package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"setlist/api/internal/migrations"
	"setlist/api/internal/sse"
	"setlist/api/internal/store"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestDecodeRejectsUnknownFields(t *testing.T) {
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"songId":"luzes","unexpected":true}`))
	w := httptest.NewRecorder()
	var body struct {
		SongID string `json:"songId"`
	}
	if err := decode(w, r, &body); err == nil {
		t.Fatal("expected unknown field to be rejected")
	}
}

func testAPI(t *testing.T) (*sql.DB, http.Handler) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL handler integration tests")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err = db.PingContext(ctx); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err = migrations.Apply(ctx, db); err != nil {
		db.Close()
		t.Fatal(err)
	}
	return db, New(store.New(db), sse.New(), "test-admin-token", false, "http://setlist.test").Router()
}

func TestVoteHandlerCreatesGuestCookieAndEnforcesLimit(t *testing.T) {
	db, api := testAPI(t)
	defer db.Close()
	req := httptest.NewRequest(http.MethodPost, "/shows/aurora-001/vote", strings.NewReader(`{"songId":"luzes"}`))
	req.Header.Set("Content-Type", "application/json")
	first := httptest.NewRecorder()
	api.ServeHTTP(first, req)
	if first.Code != http.StatusOK {
		t.Fatalf("first vote: status=%d body=%s", first.Code, first.Body.String())
	}
	cookies := first.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "setlist_session" || !cookies[0].HttpOnly {
		t.Fatalf("expected secure guest session cookie, got %+v", cookies)
	}
	secondReq := httptest.NewRequest(http.MethodPost, "/shows/aurora-001/vote", strings.NewReader(`{"songId":"orbita"}`))
	secondReq.Header.Set("Content-Type", "application/json")
	secondReq.AddCookie(cookies[0])
	second := httptest.NewRecorder()
	api.ServeHTTP(second, secondReq)
	if second.Code != http.StatusConflict {
		t.Fatalf("second vote: status=%d body=%s", second.Code, second.Body.String())
	}
}

func TestDiscoveryEndpointsReadFromPostgres(t *testing.T) {
	db, api := testAPI(t)
	defer db.Close()
	for _, path := range []string{"/shows?genre=MPB&city=Salvador", "/ranking", "/activity", "/stats", "/shows/jardim-006/timeline"} {
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%s status=%d body=%s", path, w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	api.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/shows?genre=MPB&city=Salvador", nil))
	var shows []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &shows); err != nil {
		t.Fatal(err)
	}
	if len(shows) != 1 || shows[0]["id"] != "jardim-006" {
		t.Fatalf("filtered shows=%s", w.Body.String())
	}
}
