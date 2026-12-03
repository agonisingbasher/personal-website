package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"setlist/api/internal/models"
)

var (
	ErrNotFound          = errors.New("not found")
	ErrInvalid           = errors.New("invalid input")
	ErrRateLimit         = errors.New("rate limit")
	ErrVoteLimit         = errors.New("vote limit reached")
	ErrVoteClosed        = errors.New("voting is not open")
	ErrSimulatorDisabled = errors.New("simulator is paused")
	ErrSimulatorQuota    = errors.New("simulator hourly limit reached")
	ErrAccountUnverified = errors.New("account is inactive or unverified")
)

type Store struct{ DB *sql.DB }
type dbtx interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func New(db *sql.DB) *Store { return &Store{DB: db} }

func randomID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:], nil
}

func (s *Store) EnsureSession(ctx context.Context, token string) (sessionID, newToken string, created bool, err error) {
	if token != "" {
		hash := sha256.Sum256([]byte(token))
		err = s.DB.QueryRowContext(ctx, `UPDATE sessions SET last_used_at=now() WHERE token_hash=$1 AND revoked_at IS NULL AND expires_at>now() RETURNING id::text`, hash[:]).Scan(&sessionID)
		if err == nil {
			return sessionID, token, false, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", "", false, err
		}
	}
	id, err := randomID()
	if err != nil {
		return "", "", false, err
	}
	b := make([]byte, 32)
	if _, err = rand.Read(b); err != nil {
		return "", "", false, err
	}
	newToken = hex.EncodeToString(b)
	hash := sha256.Sum256([]byte(newToken))
	_, err = s.DB.ExecContext(ctx, `INSERT INTO sessions(id, token_hash, expires_at) VALUES($1,$2,now()+interval '30 days')`, id, hash[:])
	return id, newToken, true, err
}

func (s *Store) ListFiltered(ctx context.Context, genre, city, status, order string) ([]models.Show, error) {
	query := `SELECT e.id::text FROM events e WHERE ($1='' OR e.genre=$1) AND ($2='' OR e.city=$2) AND ($3='' OR e.status=$3) `
	if order == "popular" {
		query += `ORDER BY (SELECT count(*) FROM votes v WHERE v.event_id=e.id AND v.source='real' AND v.is_active) DESC, e.starts_at`
	} else {
		query += `ORDER BY e.starts_at`
	}
	rows, err := s.DB.QueryContext(ctx, query, genre, city, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	out := make([]models.Show, 0, len(ids))
	for _, id := range ids {
		v, e := loadShow(ctx, s.DB, id)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Store) GetShow(ctx context.Context, slug string) (models.Show, error) {
	var id string
	if err := s.DB.QueryRowContext(ctx, `SELECT id::text FROM events WHERE slug=$1`, slug).Scan(&id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return models.Show{}, ErrNotFound
		}
		return models.Show{}, err
	}
	return loadShow(ctx, s.DB, id)
}

func loadShow(ctx context.Context, q dbtx, id string) (models.Show, error) {
	var v models.Show
	err := q.QueryRowContext(ctx, `SELECT slug,artist,city,starts_at,status,genre,voting_status,max_votes_per_user,allow_vote_change,checkin_enabled,checkin_visibility,checkin_retention_days,checkin_cooldown_seconds FROM events WHERE id=$1`, id).Scan(&v.ID, &v.Artist, &v.City, &v.Date, &v.Status, &v.Genre, &v.VotingStatus, &v.MaxVotesPerUser, &v.AllowVoteChange, &v.CheckinEnabled, &v.CheckinVisibility, &v.CheckinRetentionDays, &v.CheckinCooldownSeconds)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return v, ErrNotFound
		}
		return v, err
	}
	rows, err := q.QueryContext(ctx, `SELECT s.slug,s.title,
 count(v.id) FILTER (WHERE v.source='real' AND v.is_active)::int,
 count(v.id) FILTER (WHERE v.source='simulated' AND v.is_active)::int
 FROM event_songs es JOIN songs s ON s.id=es.song_id
 LEFT JOIN votes v ON v.event_id=es.event_id AND v.song_id=es.song_id AND v.is_active
 WHERE es.event_id=$1 AND es.is_active GROUP BY s.slug,s.title,es.display_order ORDER BY es.display_order`, id)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	v.Songs = []models.Song{}
	for rows.Next() {
		var song models.Song
		if err = rows.Scan(&song.ID, &song.Title, &song.Votes, &song.SimulatedVotes); err != nil {
			return v, err
		}
		v.Songs = append(v.Songs, song)
	}
	return v, rows.Err()
}

func (s *Store) CastVote(ctx context.Context, showSlug, songSlug string, identity models.VoteIdentity) (models.Show, error) {
	if identity.Source != "real" && identity.Source != "simulated" {
		return models.Show{}, ErrInvalid
	}
	if (identity.Source == "real" && (identity.SessionID == "" || identity.ActorID != "")) || (identity.Source == "simulated" && (identity.ActorID == "" || identity.SessionID != "" || identity.UserID != "")) {
		return models.Show{}, ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return models.Show{}, err
	}
	defer tx.Rollback()
	if identity.Source == "simulated" {
		var enabled bool
		var quota int
		var raw []byte
		if err = tx.QueryRowContext(ctx, `SELECT enabled,max_votes_per_hour,eligible FROM simulator_settings WHERE singleton=true FOR UPDATE`).Scan(&enabled, &quota, &raw); err != nil {
			return models.Show{}, err
		}
		if !enabled {
			return models.Show{}, ErrSimulatorDisabled
		}
		var eligible []models.EligibleSong
		if err = json.Unmarshal(raw, &eligible); err != nil {
			return models.Show{}, err
		}
		allowed := false
		for _, item := range eligible {
			if item.ShowID == showSlug && item.SongID == songSlug {
				allowed = true
				break
			}
		}
		if !allowed {
			return models.Show{}, ErrInvalid
		}
		var used int
		if err = tx.QueryRowContext(ctx, `SELECT count(*)::int FROM event_activity WHERE source='simulated' AND kind IN ('vote.created','vote.changed') AND created_at>=now()-interval '1 hour'`).Scan(&used); err != nil {
			return models.Show{}, err
		}
		if used >= quota {
			return models.Show{}, ErrSimulatorQuota
		}
	}
	if identity.Source == "real" && identity.UserID != "" {
		var active, verified bool
		if err = tx.QueryRowContext(ctx, `SELECT status='active',email_verified_at IS NOT NULL FROM users WHERE id=$1 FOR UPDATE`, identity.UserID).Scan(&active, &verified); err != nil {
			return models.Show{}, err
		}
		if !active || !verified {
			return models.Show{}, ErrAccountUnverified
		}
		var sessionID string
		if err = tx.QueryRowContext(ctx, `SELECT id::text FROM sessions WHERE id=$1 AND user_id=$2 AND revoked_at IS NULL AND expires_at>now() FOR UPDATE`, identity.SessionID, identity.UserID).Scan(&sessionID); err != nil {
			if errors.Is(err,sql.ErrNoRows) { return models.Show{},ErrInvalid }; return models.Show{},err
		}
	} else if identity.Source == "real" {
		var sessionID string
		if err = tx.QueryRowContext(ctx, `SELECT id::text FROM sessions WHERE id=$1 AND user_id IS NULL AND revoked_at IS NULL AND expires_at>now() FOR UPDATE`, identity.SessionID).Scan(&sessionID); err != nil {
			if errors.Is(err,sql.ErrNoRows) { return models.Show{},ErrInvalid }; return models.Show{},err
		}
	}
	var eventID, votingStatus string
	var maxVotes int
	var allowChange bool
	var starts, ends sql.NullTime
	err = tx.QueryRowContext(ctx, `SELECT id::text,voting_status,max_votes_per_user,allow_vote_change,voting_starts_at,voting_ends_at FROM events WHERE slug=$1 FOR UPDATE`, showSlug).Scan(&eventID, &votingStatus, &maxVotes, &allowChange, &starts, &ends)
	if errors.Is(err, sql.ErrNoRows) {
		return models.Show{}, ErrNotFound
	}
	if err != nil {
		return models.Show{}, err
	}
	now := time.Now().UTC()
	if votingStatus != "open" || (starts.Valid && now.Before(starts.Time)) || (ends.Valid && !now.Before(ends.Time)) {
		return models.Show{}, ErrVoteClosed
	}
	var songID string
	err = tx.QueryRowContext(ctx, `SELECT s.id::text FROM songs s JOIN event_songs es ON es.song_id=s.id WHERE es.event_id=$1 AND s.slug=$2 AND es.is_active`, eventID, songSlug).Scan(&songID)
	if errors.Is(err, sql.ErrNoRows) {
		return models.Show{}, ErrInvalid
	}
	if err != nil {
		return models.Show{}, err
	}
	identityColumn := "session_id"
	identityValue := identity.SessionID
	if identity.Source == "simulated" {
		identityColumn = "simulated_actor_id"
		identityValue = identity.ActorID
	} else if identity.UserID != "" {
		identityColumn = "user_id"
		identityValue = identity.UserID
	}
	rows, err := tx.QueryContext(ctx, `SELECT id::text,song_id::text FROM votes WHERE event_id=$1 AND source=$2 AND is_active AND `+identityColumn+`=$3 ORDER BY created_at,id FOR UPDATE`, eventID, identity.Source, identityValue)
	if err != nil {
		return models.Show{}, err
	}
	type ownedVote struct{ id, song string }
	owned := []ownedVote{}
	for rows.Next() {
		var v ownedVote
		if err = rows.Scan(&v.id, &v.song); err != nil {
			rows.Close()
			return models.Show{}, err
		}
		owned = append(owned, v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return models.Show{}, err
	}
	for _, v := range owned {
		if v.song == songID {
			if err = tx.Commit(); err != nil {
				return models.Show{}, err
			}
			return s.GetShow(ctx, showSlug)
		}
	}
	action := "created"
	var voteID string
	var oldSong any
	if len(owned) >= maxVotes {
		if !allowChange {
			return models.Show{}, ErrVoteLimit
		}
		voteID = owned[0].id
		oldSong = owned[0].song
		action = "changed"
		_, err = tx.ExecContext(ctx, `UPDATE votes SET song_id=$1,updated_at=$2 WHERE id=$3`, songID, now, voteID)
		if err != nil {
			return models.Show{}, fmt.Errorf("replace vote: %w", err)
		}
	} else {
		voteID, err = randomID()
		if err != nil {
			return models.Show{}, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO votes(id,event_id,song_id,session_id,user_id,simulated_actor_id,source,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$8)`, voteID, eventID, songID, nullIfEmpty(identity.SessionID), nullIfEmpty(identity.UserID), nullIfEmpty(identity.ActorID), identity.Source, now)
		if err != nil {
			return models.Show{}, err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO vote_history(vote_id,event_id,old_song_id,new_song_id,session_id,user_id,simulated_actor_id,source,action,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, voteID, eventID, oldSong, songID, nullIfEmpty(identity.SessionID), nullIfEmpty(identity.UserID), nullIfEmpty(identity.ActorID), identity.Source, action, now)
	if err != nil {
		return models.Show{}, err
	}
	show, err := loadShow(ctx, tx, eventID)
	if err != nil {
		return models.Show{}, err
	}
	payload, _ := json.Marshal(map[string]any{"show": show, "songId": songSlug, "source": identity.Source})
	kind := "vote.created"
	if action == "changed" {
		kind = "vote.changed"
	}
	if _, err = appendActivity(ctx, tx, eventID, kind, identity.Source, payload, now); err != nil {
		return models.Show{}, err
	}
	if err = tx.Commit(); err != nil {
		return models.Show{}, err
	}
	return show, nil
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func appendActivity(ctx context.Context, tx *sql.Tx, eventID, kind, source string, payload []byte, at time.Time) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, `INSERT INTO event_activity(event_id,kind,source,payload,created_at) VALUES($1,$2,$3,$4,$5) RETURNING id`, eventID, kind, source, payload, at).Scan(&id)
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO outbox_events(activity_id) VALUES($1)`, id)
	return id, err
}

func (s *Store) Checkin(ctx context.Context, showSlug, vibe, displayName string, shareName bool, identity models.VoteIdentity) (string, error) {
	if identity.SessionID == "" || identity.Source != "real" {
		return "", ErrInvalid
	}
	if !validVibe(vibe) {
		return "", ErrInvalid
	}
	displayName = strings.TrimSpace(displayName)
	if len([]rune(displayName)) > 60 {
		return "", ErrInvalid
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var sessionID string
	if identity.UserID == "" {
		err = tx.QueryRowContext(ctx, `SELECT id::text FROM sessions WHERE id=$1 AND user_id IS NULL AND revoked_at IS NULL AND expires_at>now() FOR UPDATE`, identity.SessionID).Scan(&sessionID)
	} else {
		var active, verified bool
		if err = tx.QueryRowContext(ctx, `SELECT status='active',email_verified_at IS NOT NULL FROM users WHERE id=$1 FOR UPDATE`, identity.UserID).Scan(&active,&verified); err == nil && active && verified {
			err = tx.QueryRowContext(ctx, `SELECT id::text FROM sessions WHERE id=$1 AND user_id=$2 AND revoked_at IS NULL AND expires_at>now() FOR UPDATE`, identity.SessionID,identity.UserID).Scan(&sessionID)
		} else if err == nil { err=ErrAccountUnverified }
	}
	if errors.Is(err,sql.ErrNoRows) { return "",ErrInvalid }; if err != nil { return "",err }
	var eventID, visibility string
	var enabled bool
	var cooldown int
	var retention int
	err = tx.QueryRowContext(ctx, `SELECT id::text,checkin_enabled,checkin_visibility,checkin_cooldown_seconds,checkin_retention_days FROM events WHERE slug=$1 FOR UPDATE`, showSlug).Scan(&eventID, &enabled, &visibility, &cooldown, &retention)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if !enabled {
		return "", ErrVoteClosed
	}
	var id string
	var updated time.Time
	if identity.UserID != "" {
		err = tx.QueryRowContext(ctx, `SELECT id::text,updated_at FROM checkins WHERE event_id=$1 AND user_id=$2 FOR UPDATE`, eventID, identity.UserID).Scan(&id, &updated)
	} else {
		err = tx.QueryRowContext(ctx, `SELECT id::text,updated_at FROM checkins WHERE event_id=$1 AND session_id=$2 FOR UPDATE`, eventID, identity.SessionID).Scan(&id, &updated)
	}
	if err == nil && time.Since(updated) < time.Duration(cooldown)*time.Second {
		return "", ErrRateLimit
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	name := any(nil)
	if visibility == "public" && shareName && displayName != "" {
		name = displayName
	}
	if errors.Is(err, sql.ErrNoRows) {
		id, err = randomID()
		if err != nil {
			return "", err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO checkins(id,event_id,session_id,user_id,vibe,display_name,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,now(),now())`, id, eventID, identity.SessionID, nullIfEmpty(identity.UserID), vibe, name)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE checkins SET vibe=$1,display_name=$2,updated_at=now() WHERE id=$3`, vibe, name, id)
	}
	if err != nil {
		return "", err
	}
	payload, _ := json.Marshal(map[string]any{"vibe": vibe, "displayName": name, "source": "real"})
	if _, err = appendActivity(ctx, tx, eventID, "checkin.created", "real", payload, time.Now().UTC()); err != nil {
		return "", err
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	return id, nil
}

func validVibe(v string) bool { return v == "rock" || v == "eletronico" || v == "mpb" || v == "indie" }

func (s *Store) Stats(ctx context.Context) (models.Stats, error) {
	shows, err := s.ListFiltered(ctx, "", "", "", "date")
	if err != nil {
		return models.Stats{}, err
	}
	out := models.Stats{Shows: shows, Vibes: []models.VibeCount{}}
	err = s.DB.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE source='real' AND is_active),count(*) FILTER (WHERE source='simulated' AND is_active) FROM votes`).Scan(&out.RealVotes, &out.SimulatedVotes)
	if err != nil {
		return out, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT vibe,count(*)::int FROM checkins WHERE source='real' GROUP BY vibe ORDER BY vibe`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var v models.VibeCount
		if err = rows.Scan(&v.Vibe, &v.Count); err != nil {
			return out, err
		}
		out.Vibes = append(out.Vibes, v)
	}
	return out, rows.Err()
}

func (s *Store) StatsSnapshot(ctx context.Context)(models.Stats,int64,error){
	tx,err:=s.DB.BeginTx(ctx,&sql.TxOptions{Isolation:sql.LevelRepeatableRead,ReadOnly:true});if err!=nil{return models.Stats{},0,err};defer tx.Rollback()
	stats:=models.Stats{Shows:[]models.Show{},Vibes:[]models.VibeCount{}}
	rows,err:=tx.QueryContext(ctx,`SELECT id::text FROM events ORDER BY starts_at`);if err!=nil{return stats,0,err};ids:=[]string{};for rows.Next(){var id string;if err=rows.Scan(&id);err!=nil{rows.Close();return stats,0,err};ids=append(ids,id)};if err=rows.Err();err!=nil{rows.Close();return stats,0,err};rows.Close()
	for _,id:=range ids{show,e:=loadShow(ctx,tx,id);if e!=nil{return stats,0,e};stats.Shows=append(stats.Shows,show)}
	if err=tx.QueryRowContext(ctx,`SELECT count(*) FILTER (WHERE source='real' AND is_active),count(*) FILTER (WHERE source='simulated' AND is_active) FROM votes`).Scan(&stats.RealVotes,&stats.SimulatedVotes);err!=nil{return stats,0,err}
	rows,err=tx.QueryContext(ctx,`SELECT vibe,count(*)::int FROM checkins WHERE source='real' GROUP BY vibe ORDER BY vibe`);if err!=nil{return stats,0,err};for rows.Next(){var vibe models.VibeCount;if err=rows.Scan(&vibe.Vibe,&vibe.Count);err!=nil{rows.Close();return stats,0,err};stats.Vibes=append(stats.Vibes,vibe)};if err=rows.Err();err!=nil{rows.Close();return stats,0,err};rows.Close()
	var watermark int64;if err=tx.QueryRowContext(ctx,`SELECT coalesce(max(id),0) FROM event_activity`).Scan(&watermark);err!=nil{return stats,0,err}
	if err=tx.Commit();err!=nil{return stats,0,err};return stats,watermark,nil
}

func (s *Store) Ranking(ctx context.Context) ([]models.RankingEntry, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT e.slug,e.artist,s.slug,s.title,count(v.id) FILTER(WHERE v.source='real' AND v.is_active)::int,count(v.id) FILTER(WHERE v.source='simulated' AND v.is_active)::int FROM event_songs es JOIN events e ON e.id=es.event_id JOIN songs s ON s.id=es.song_id LEFT JOIN votes v ON v.event_id=e.id AND v.song_id=s.id GROUP BY e.slug,e.artist,s.slug,s.title ORDER BY count(v.id) FILTER(WHERE v.source='real' AND v.is_active) DESC,count(v.id) FILTER(WHERE v.source='simulated' AND v.is_active) DESC LIMIT 10`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.RankingEntry{}
	for rows.Next() {
		var v models.RankingEntry
		if err = rows.Scan(&v.ShowID, &v.Artist, &v.SongID, &v.Title, &v.Votes, &v.SimulatedVotes); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) Activity(ctx context.Context) ([]models.Activity, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT a.id,a.event_id::text,a.kind,a.source,a.payload,a.created_at FROM event_activity a WHERE a.created_at>now()-interval '24 hours' ORDER BY a.id DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Activity{}
	for rows.Next() {
		var v models.Activity
		var at time.Time
		if err = rows.Scan(&v.ID, &v.EventID, &v.Kind, &v.Source, &v.Payload, &at); err != nil {
			return nil, err
		}
		v.CreatedAt = at.UTC().Format(time.RFC3339)
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) ActivityWatermark(ctx context.Context) (int64,error) {
	var id int64
	err:=s.DB.QueryRowContext(ctx,`SELECT coalesce(max(id),0) FROM event_activity`).Scan(&id)
	return id,err
}

func (s *Store) CountActivityAfterAll(ctx context.Context,after int64)(int,error){
	var n int
	err:=s.DB.QueryRowContext(ctx,`SELECT count(*)::int FROM event_activity WHERE id>$1`,after).Scan(&n)
	return n,err
}

func (s *Store) ActivityAfterAll(ctx context.Context,after int64,limit int)([]models.Activity,error){
	if limit<1||limit>1000{limit=500}
	rows,err:=s.DB.QueryContext(ctx,`SELECT id,event_id::text,kind,source,payload,created_at FROM event_activity WHERE id>$1 ORDER BY id LIMIT $2`,after,limit)
	if err!=nil{return nil,err};defer rows.Close()
	out:=[]models.Activity{}
	for rows.Next(){var item models.Activity;var at time.Time;if err=rows.Scan(&item.ID,&item.EventID,&item.Kind,&item.Source,&item.Payload,&at);err!=nil{return nil,err};item.CreatedAt=at.UTC().Format(time.RFC3339);out=append(out,item)}
	return out,rows.Err()
}

func (s *Store) Watermark(ctx context.Context, slug string) (string, int64, error) {
	var eventID string
	if err := s.DB.QueryRowContext(ctx, `SELECT id::text FROM events WHERE slug=$1`, slug).Scan(&eventID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", 0, ErrNotFound
		}
		return "", 0, err
	}
	var id int64
	err := s.DB.QueryRowContext(ctx, `SELECT coalesce(max(id),0) FROM event_activity WHERE event_id=$1`, eventID).Scan(&id)
	return eventID, id, err
}

func (s *Store) LiveSnapshot(ctx context.Context, slug string) (string, int64, models.Show, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return "", 0, models.Show{}, err
	}
	defer tx.Rollback()
	var eventID string
	if err = tx.QueryRowContext(ctx, `SELECT id::text FROM events WHERE slug=$1`, slug).Scan(&eventID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", 0, models.Show{}, ErrNotFound
		}
		return "", 0, models.Show{}, err
	}
	var watermark int64
	if err = tx.QueryRowContext(ctx, `SELECT coalesce(max(id),0) FROM event_activity WHERE event_id=$1`, eventID).Scan(&watermark); err != nil {
		return "", 0, models.Show{}, err
	}
	show, err := loadShow(ctx, tx, eventID)
	if err != nil {
		return "", 0, models.Show{}, err
	}
	if err = tx.Commit(); err != nil {
		return "", 0, models.Show{}, err
	}
	return eventID, watermark, show, nil
}

func (s *Store) Timeline(ctx context.Context, slug string) ([]models.Activity, error) {
	var eventID string
	if err := s.DB.QueryRowContext(ctx, `SELECT id::text FROM events WHERE slug=$1`, slug).Scan(&eventID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,event_id::text,kind,source,payload,created_at FROM event_activity WHERE event_id=$1 AND kind IN ('vote.created','vote.changed') AND created_at>=now()-interval '30 minutes' ORDER BY id DESC LIMIT 500`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Activity{}
	for rows.Next() {
		var v models.Activity
		var at time.Time
		if err = rows.Scan(&v.ID, &v.EventID, &v.Kind, &v.Source, &v.Payload, &at); err != nil {
			return nil, err
		}
		v.CreatedAt = at.UTC().Format(time.RFC3339)
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) ActivityAfter(ctx context.Context, eventID string, after, through int64, limit int) ([]models.Activity, error) {
	if limit < 1 || limit > 1000 {
		limit = 500
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id,event_id::text,kind,source,payload,created_at FROM event_activity WHERE event_id=$1 AND id>$2 AND id<=$3 ORDER BY id LIMIT $4`, eventID, after, through, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Activity{}
	for rows.Next() {
		var v models.Activity
		var at time.Time
		if err = rows.Scan(&v.ID, &v.EventID, &v.Kind, &v.Source, &v.Payload, &at); err != nil {
			return nil, err
		}
		v.CreatedAt = at.UTC().Format(time.RFC3339)
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) CountActivityAfter(ctx context.Context, eventID string, after int64) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT count(*)::int FROM event_activity WHERE event_id=$1 AND id>$2`, eventID, after).Scan(&n)
	return n, err
}

type OutboxItem struct {
	EventID  string
	Activity models.Activity
}

func (s *Store) ClaimOutbox(ctx context.Context, limit int) ([]OutboxItem, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT o.id,a.id,a.event_id::text,a.kind,a.source,a.payload,a.created_at FROM outbox_events o JOIN event_activity a ON a.id=o.activity_id WHERE o.published_at IS NULL AND o.available_at<=now() ORDER BY o.id LIMIT $1 FOR UPDATE OF o SKIP LOCKED`, limit)
	if err != nil {
		return nil, err
	}
	type pending struct {
		outboxID int64
		item     OutboxItem
	}
	list := []pending{}
	for rows.Next() {
		var p pending
		var at time.Time
		if err = rows.Scan(&p.outboxID, &p.item.Activity.ID, &p.item.Activity.EventID, &p.item.Activity.Kind, &p.item.Activity.Source, &p.item.Activity.Payload, &at); err != nil {
			rows.Close()
			return nil, err
		}
		p.item.EventID = p.item.Activity.EventID
		p.item.Activity.CreatedAt = at.UTC().Format(time.RFC3339)
		list = append(list, p)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for _, p := range list {
		if _, err = tx.ExecContext(ctx, `UPDATE outbox_events SET published_at=now(),attempts=attempts+1 WHERE id=$1`, p.outboxID); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	out := make([]OutboxItem, len(list))
	for i, p := range list {
		out[i] = p.item
	}
	return out, nil
}

func (s *Store) SimulatorConfig(ctx context.Context) (models.SimulatorConfig, error) {
	var c models.SimulatorConfig
	var eligible []byte
	err := s.DB.QueryRowContext(ctx, `SELECT enabled,min_interval_seconds,max_interval_seconds,max_votes_per_hour,eligible FROM simulator_settings WHERE singleton=true`).Scan(&c.Enabled, &c.MinIntervalSeconds, &c.MaxIntervalSeconds, &c.MaxVotesPerHour, &eligible)
	if err != nil {
		return c, err
	}
	err = json.Unmarshal(eligible, &c.Eligible)
	return c, err
}

func (s *Store) SaveSimulatorConfig(ctx context.Context, c models.SimulatorConfig) error {
	if c.MinIntervalSeconds < 1 || c.MaxIntervalSeconds < c.MinIntervalSeconds || c.MaxIntervalSeconds > 86400 || c.MaxVotesPerHour < 1 || c.MaxVotesPerHour > 10000 || len(c.Eligible) > 500 {
		return ErrInvalid
	}
	for _, e := range c.Eligible {
		if e.Weight < 1 || e.Weight > 1000 {
			return ErrInvalid
		}
		var ok bool
		err := s.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM events ev JOIN event_songs es ON es.event_id=ev.id JOIN songs so ON so.id=es.song_id WHERE ev.slug=$1 AND so.slug=$2 AND es.is_active)`, e.ShowID, e.SongID).Scan(&ok)
		if err != nil {
			return err
		}
		if !ok {
			return ErrInvalid
		}
	}
	if c.Eligible == nil {
		c.Eligible = []models.EligibleSong{}
	}
	encoded, err := json.Marshal(c.Eligible)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE simulator_settings SET enabled=$1,min_interval_seconds=$2,max_interval_seconds=$3,max_votes_per_hour=$4,eligible=$5,updated_at=now() WHERE singleton=true`, c.Enabled, c.MinIntervalSeconds, c.MaxIntervalSeconds, c.MaxVotesPerHour, encoded)
	return err
}

func (s *Store) SimulatedCountSince(ctx context.Context, since time.Time) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT count(*)::int FROM event_activity WHERE source='simulated' AND kind IN ('vote.created','vote.changed') AND created_at >= $1`, since).Scan(&n)
	return n, err
}
func (s *Store) SimulatorActors(ctx context.Context) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id::text FROM simulator_agents ORDER BY label`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *Store) SimulatorVoteCounts(ctx context.Context) (map[string]int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT e.slug||':'||so.slug,count(*)::int FROM votes v JOIN events e ON e.id=v.event_id JOIN songs so ON so.id=v.song_id WHERE v.source='simulated' AND v.is_active GROUP BY e.slug,so.slug`)
	if err != nil { return nil, err }
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() { var key string; var n int; if err=rows.Scan(&key,&n); err!=nil { return nil,err }; counts[key]=n }
	return counts,rows.Err()
}

func (s *Store) ClearSimulated(ctx context.Context) (int64, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE simulator_settings SET enabled=false,updated_at=now() WHERE singleton=true`); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM event_activity WHERE source='simulated'`); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM vote_history WHERE source='simulated'`); err != nil {
		return 0, err
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM votes WHERE source='simulated'`)
	if err != nil {
		return 0, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	if n > 0 {
		rows, err := tx.QueryContext(ctx, `SELECT id::text FROM events ORDER BY starts_at`)
		if err != nil {
			return 0, err
		}
		eventIDs := []string{}
		for rows.Next() {
			var id string
			if err = rows.Scan(&id); err != nil {
				rows.Close()
				return 0, err
			}
			eventIDs = append(eventIDs, id)
		}
		if err = rows.Err(); err != nil {
			rows.Close()
			return 0, err
		}
		rows.Close()
		for _, eventID := range eventIDs {
			show, e := loadShow(ctx, tx, eventID)
			if e != nil {
				return 0, e
			}
			payload, _ := json.Marshal(map[string]any{"show": show, "source": "system"})
			if _, e = appendActivity(ctx, tx, eventID, "simulator.cleared", "system", payload, time.Now().UTC()); e != nil {
				return 0, e
			}
		}
	}
	return n, tx.Commit()
}

func (s *Store) PruneExpired(ctx context.Context) error {
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM auth_tokens WHERE expires_at<now() OR consumed_at<now()-interval '7 days'`); err != nil { return err }
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM auth_rate_limits WHERE updated_at<now()-interval '30 days'`); err != nil { return err }
	_, err := s.DB.ExecContext(ctx, `DELETE FROM event_activity a USING events e WHERE a.event_id=e.id AND a.kind='checkin.created' AND a.created_at < now()-(e.checkin_retention_days * interval '1 day')`)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `DELETE FROM checkins c USING events e WHERE c.event_id=e.id AND c.created_at < now()-(e.checkin_retention_days * interval '1 day')`)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `DELETE FROM event_activity WHERE created_at < now()-interval '90 days'`)
	return err
}
