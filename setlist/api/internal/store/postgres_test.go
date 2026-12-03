package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"setlist/api/internal/migrations"
	"setlist/api/internal/models"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func testDB(t *testing.T) (*sql.DB, *Store) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration tests")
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
	return db, New(db)
}
func guest(t *testing.T, s *Store) string {
	t.Helper()
	id, _, _, err := s.EnsureSession(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestMigrationsSeedEightShowsAndSongs(t *testing.T) {
	db, s := testDB(t)
	defer db.Close()
	shows, err := s.ListFiltered(context.Background(), "", "", "", "date")
	if err != nil {
		t.Fatal(err)
	}
	if len(shows) != 8 {
		t.Fatalf("seeded shows=%d, want 8", len(shows))
	}
	for _, show := range shows {
		if len(show.Songs) != 3 {
			t.Errorf("%s songs=%d, want 3", show.ID, len(show.Songs))
		}
	}
}

func TestVoteIsPersistentAndEnforcesPerEventLimit(t *testing.T) {
	db, s := testDB(t)
	defer db.Close()
	session := guest(t, s)
	ctx := context.Background()
	before, err := s.GetShow(ctx, "aurora-001")
	if err != nil {
		t.Fatal(err)
	}
	show, err := s.CastVote(ctx, "aurora-001", "luzes", models.VoteIdentity{SessionID: session, Source: "real"})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.DB.Close(); err != nil {
		t.Fatal(err)
	}
	db2 := newTestDB(t)
	defer db2.Close()
	after, err := New(db2).GetShow(ctx, "aurora-001")
	if err != nil {
		t.Fatal(err)
	}
	if voteCount(after, "luzes") != voteCount(before, "luzes")+1 {
		t.Fatalf("vote did not survive database/API store restart: before=%+v response=%+v after=%+v", before, show, after)
	}
	if _, err = New(db2).CastVote(ctx, "aurora-001", "orbita", models.VoteIdentity{SessionID: session, Source: "real"}); !errors.Is(err, ErrVoteLimit) {
		t.Fatalf("second active vote error=%v, want ErrVoteLimit", err)
	}
}

func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("pgx", os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Ping(); err != nil {
		db.Close()
		t.Fatal(err)
	}
	return db
}
func voteCount(show models.Show, song string) int {
	for _, v := range show.Songs {
		if v.ID == song {
			return v.Votes
		}
	}
	return -1
}

func TestVoteChangeIsRecordedOnlyWhenEventAllowsIt(t *testing.T) {
	db, s := testDB(t)
	defer db.Close()
	ctx := context.Background()
	session := guest(t, s)
	identity := models.VoteIdentity{SessionID: session, Source: "real"}
	if _, err := s.CastVote(ctx, "aurora-001", "luzes", identity); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CastVote(ctx, "aurora-001", "orbita", identity); !errors.Is(err, ErrVoteLimit) {
		t.Fatalf("change while disabled error=%v", err)
	}
	if _, err := db.Exec(`UPDATE events SET allow_vote_change=true WHERE slug='aurora-001'`); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`UPDATE events SET allow_vote_change=false WHERE slug='aurora-001'`)
	if _, err := s.CastVote(ctx, "aurora-001", "orbita", identity); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM vote_history h WHERE h.session_id=$1 AND h.action='changed'`, session).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("change history rows=%d, want 1", n)
	}
}

func TestConcurrentVotesRespectOneActiveVote(t *testing.T) {
	db, s := testDB(t)
	defer db.Close()
	ctx := context.Background()
	session := guest(t, s)
	identity := models.VoteIdentity{SessionID: session, Source: "real"}
	songs := []string{"luzes", "orbita", "neon"}
	var wg sync.WaitGroup
	var mu sync.Mutex
	success, limited := 0, 0
	errs := []error{}
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func(song string) {
			defer wg.Done()
			_, err := s.CastVote(ctx, "aurora-001", song, identity)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				success++
			case errors.Is(err, ErrVoteLimit):
				limited++
			default:
				errs = append(errs, err)
			}
		}(songs[i%len(songs)])
	}
	wg.Wait()
	if len(errs) > 0 {
		t.Fatalf("unexpected concurrent errors: %v", errs)
	}
	if success == 0 || limited == 0 {
		t.Fatalf("success=%d limited=%d; expected one winning request and rejected alternatives", success, limited)
	}
	var active int
	if err := db.QueryRow(`SELECT count(*) FROM votes WHERE source='real' AND session_id=$1 AND event_id=(SELECT id FROM events WHERE slug='aurora-001')`, session).Scan(&active); err != nil {
		t.Fatal(err)
	}
	if active != 1 {
		t.Fatalf("active votes=%d, want 1", active)
	}
}

func TestSimulatedVotesAreSeparatedAndOnlySimulatedRowsCanBeCleared(t *testing.T) {
	db, s := testDB(t)
	defer db.Close()
	ctx := context.Background()
	session := guest(t, s)
	if err := s.SaveSimulatorConfig(ctx, models.SimulatorConfig{Enabled: true, MinIntervalSeconds: 1, MaxIntervalSeconds: 2, MaxVotesPerHour: 10, Eligible: []models.EligibleSong{{ShowID: "aurora-001", SongID: "luzes", Weight: 1}, {ShowID: "aurora-001", SongID: "orbita", Weight: 1}, {ShowID: "aurora-001", SongID: "neon", Weight: 1}}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = s.SaveSimulatorConfig(context.Background(), models.SimulatorConfig{Enabled: false, MinIntervalSeconds: 20, MaxIntervalSeconds: 90, MaxVotesPerHour: 30, Eligible: []models.EligibleSong{}})
	})
	before, err := s.GetShow(ctx, "aurora-001")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CastVote(ctx, "aurora-001", "luzes", models.VoteIdentity{SessionID: session, Source: "real"}); err != nil {
		t.Fatal(err)
	}
	actors, err := s.SimulatorActors(ctx)
	if err != nil || len(actors) == 0 {
		t.Fatalf("simulator actors: %v", err)
	}
	if _, err = s.CastVote(ctx, "aurora-001", "orbita", models.VoteIdentity{ActorID: actors[0], Source: "simulated"}); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`UPDATE events SET allow_vote_change=true WHERE slug='aurora-001'`); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`UPDATE events SET allow_vote_change=false WHERE slug='aurora-001'`)
	if _, err = s.CastVote(ctx, "aurora-001", "neon", models.VoteIdentity{ActorID: actors[0], Source: "simulated"}); err != nil {
		t.Fatal(err)
	}
	quota, err := s.SimulatedCountSince(ctx, time.Now().Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if quota != 2 {
		t.Fatalf("simulator quota counted %d actions, want 2 including a changed vote", quota)
	}
	if err = s.SaveSimulatorConfig(ctx, models.SimulatorConfig{Enabled: true, MinIntervalSeconds: 1, MaxIntervalSeconds: 2, MaxVotesPerHour: 2, Eligible: []models.EligibleSong{{ShowID: "aurora-001", SongID: "luzes", Weight: 1}, {ShowID: "aurora-001", SongID: "orbita", Weight: 1}, {ShowID: "aurora-001", SongID: "neon", Weight: 1}}}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CastVote(ctx, "aurora-001", "luzes", models.VoteIdentity{ActorID: actors[0], Source: "simulated"}); !errors.Is(err, ErrSimulatorQuota) {
		t.Fatalf("hourly quota error=%v, want ErrSimulatorQuota", err)
	}
	show, err := s.GetShow(ctx, "aurora-001")
	if err != nil {
		t.Fatal(err)
	}
	if voteCount(show, "luzes") != voteCount(before, "luzes")+1 {
		t.Fatal("real vote was not counted separately")
	}
	var simulatedTotal int
	var changedSongVotes int
	for _, song := range show.Songs {
		simulatedTotal += song.SimulatedVotes
		if song.ID == "neon" {
			changedSongVotes = song.SimulatedVotes
		}
	}
	if simulatedTotal != 1 || changedSongVotes != 1 {
		t.Fatalf("simulated vote totals=%d, changed song votes=%d; want one vote on neon", simulatedTotal, changedSongVotes)
	}
	if _, err = s.ClearSimulated(ctx); err != nil {
		t.Fatal(err)
	}
	after, err := s.GetShow(ctx, "aurora-001")
	if err != nil {
		t.Fatal(err)
	}
	if voteCount(after, "luzes") != voteCount(before, "luzes")+1 {
		t.Fatal("clearing simulated data removed a real vote")
	}
	for _, song := range after.Songs {
		if song.SimulatedVotes != 0 {
			t.Fatalf("simulated votes remain for %s", song.ID)
		}
	}
	config, err := s.SimulatorConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if config.Enabled {
		t.Fatal("clearing simulated data did not pause the simulator")
	}
}

func TestSimulatorConfigPersistsAndRejectsUnassociatedSongs(t *testing.T) {
	db, s := testDB(t)
	defer db.Close()
	ctx := context.Background()
	c := models.SimulatorConfig{Enabled: true, MinIntervalSeconds: 2, MaxIntervalSeconds: 5, MaxVotesPerHour: 40, Eligible: []models.EligibleSong{{ShowID: "aurora-001", SongID: "luzes", Weight: 2}, {ShowID: "aurora-001", SongID: "orbita", Weight: 1}}}
	if err := s.SaveSimulatorConfig(ctx, c); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = s.SaveSimulatorConfig(context.Background(), models.SimulatorConfig{Enabled: false, MinIntervalSeconds: 20, MaxIntervalSeconds: 90, MaxVotesPerHour: 30, Eligible: []models.EligibleSong{}})
	})
	got, err := s.SimulatorConfig(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Enabled || got.MaxVotesPerHour != 40 || len(got.Eligible) != 2 {
		t.Fatalf("persisted simulator config=%+v", got)
	}
	c.Eligible = []models.EligibleSong{{ShowID: "aurora-001", SongID: "not-associated", Weight: 1}}
	if err := s.SaveSimulatorConfig(ctx, c); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid eligibility error=%v", err)
	}
}

func TestCheckinIsAnonymousAndRateLimited(t *testing.T) {
	db, s := testDB(t)
	defer db.Close()
	ctx := context.Background()
	session := guest(t, s)
	_, err := s.Checkin(ctx, "aurora-001", "indie", "Felipe", true, models.VoteIdentity{SessionID: session, Source: "real"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Checkin(ctx, "aurora-001", "rock", "", false, models.VoteIdentity{SessionID: session, Source: "real"}); !errors.Is(err, ErrRateLimit) {
		t.Fatalf("duplicate check-in error=%v", err)
	}
	var name sql.NullString
	if err = db.QueryRow(`SELECT display_name FROM checkins WHERE session_id=$1`, session).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name.Valid {
		t.Fatal("anonymous event stored an unconsented display name")
	}
}
