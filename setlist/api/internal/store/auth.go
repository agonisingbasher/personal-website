package store

import (
	"context"
	"encoding/json"
	"crypto/sha256"
	"database/sql"
	"errors"
	"time"

	"setlist/api/internal/models"
)

type AuthCredential struct {
	ID            string
	Name          string
	Email         string
	PasswordHash  string
	Role          string
	Status        string
	EmailVerified bool
}

func (s *Store) ConsumeAuthRateLimit(ctx context.Context, scope, subject string, maximum int, window time.Duration) (bool, error) {
	if maximum < 1 || window < time.Second {
		return false, ErrInvalid
	}
	hash := sha256.Sum256([]byte(subject))
	var attempts int
	seconds := int64(window.Seconds())
	err := s.DB.QueryRowContext(ctx, `
INSERT INTO auth_rate_limits(scope,subject_hash,window_started_at,attempts)
VALUES($1,$2,now(),1)
ON CONFLICT(scope,subject_hash) DO UPDATE SET
 window_started_at=CASE WHEN auth_rate_limits.window_started_at<=now()-($3*interval '1 second') THEN now() ELSE auth_rate_limits.window_started_at END,
 attempts=CASE WHEN auth_rate_limits.window_started_at<=now()-($3*interval '1 second') THEN 1 ELSE least(auth_rate_limits.attempts,$4)+1 END,
 updated_at=now()
RETURNING attempts`, scope, hash[:], seconds, maximum).Scan(&attempts)
	return attempts <= maximum, err
}

func (s *Store) RegisterUser(ctx context.Context, name, email, normalized string, tokenHash []byte) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	userID, err := randomID()
	if err != nil {
		return false, err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO users(id,name,email,email_normalized,password_hash,status) VALUES($1,$2,$3,$4,NULL,'pending') ON CONFLICT(email_normalized) WHERE email_normalized IS NOT NULL DO NOTHING RETURNING id::text`, userID, name, email, normalized).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		var verified bool
		var status string
		err = tx.QueryRowContext(ctx, `SELECT id::text,email_verified_at IS NOT NULL,status FROM users WHERE email_normalized=$1 FOR UPDATE`, normalized).Scan(&userID, &verified, &status)
		if err != nil {
			return false, err
		}
		if verified || status != "pending" {
			return false, tx.Commit()
		}
	} else if err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE auth_tokens SET consumed_at=now() WHERE user_id=$1 AND purpose='verify_email' AND consumed_at IS NULL`, userID); err != nil {
		return false, err
	}
	id, err := randomID()
	if err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO auth_tokens(id,user_id,token_hash,purpose,expires_at) VALUES($1,$2,$3,'verify_email',$4)`, id, userID, tokenHash, time.Now().Add(24*time.Hour)); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func (s *Store) FindAuthUser(ctx context.Context, normalizedEmail string) (AuthCredential, error) {
	var u AuthCredential
	err := s.DB.QueryRowContext(ctx, `SELECT id::text,name,email,coalesce(password_hash,''),role,status,email_verified_at IS NOT NULL FROM users WHERE email_normalized=$1`, normalizedEmail).Scan(&u.ID, &u.Name, &u.Email, &u.PasswordHash, &u.Role, &u.Status, &u.EmailVerified)
	if errors.Is(err, sql.ErrNoRows) {
		return AuthCredential{}, ErrNotFound
	}
	return u, err
}

func (s *Store) VerifyEmailToken(ctx context.Context, tokenHash, passwordHash []byte) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id, userID, purpose string
	err = tx.QueryRowContext(ctx, `SELECT id::text,user_id::text,purpose FROM auth_tokens WHERE token_hash=$1 AND consumed_at IS NULL AND expires_at>now() FOR UPDATE`, tokenHash).Scan(&id, &userID, &purpose)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInvalid
	}
	if err != nil {
		return err
	}
	if purpose != "verify_email" { return ErrInvalid }
	result, err := tx.ExecContext(ctx, `UPDATE users SET email_verified_at=now(),password_hash=$1,status='active',updated_at=now() WHERE id=$2 AND status='pending' AND email_verified_at IS NULL`, string(passwordHash), userID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		if err != nil {
			return err
		}
		return ErrInvalid
	}
	if _, err = tx.ExecContext(ctx, `UPDATE auth_tokens SET consumed_at=now() WHERE user_id=$1 AND purpose='verify_email' AND consumed_at IS NULL`, userID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) AuthenticateSession(ctx context.Context, userID string, oldTokenHash, newTokenHash []byte) (models.AuthSession, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return models.AuthSession{}, err
	}
	defer tx.Rollback()
	var status string
	var verified bool
	if err = tx.QueryRowContext(ctx, `SELECT status,email_verified_at IS NOT NULL FROM users WHERE id=$1 FOR UPDATE`, userID).Scan(&status, &verified); err != nil {
		return models.AuthSession{}, err
	}
	if status != "active" || !verified {
		return models.AuthSession{}, ErrAccountUnverified
	}
	sessionID := ""
	if len(oldTokenHash) > 0 {
		err = tx.QueryRowContext(ctx, `SELECT id::text FROM sessions WHERE token_hash=$1 AND revoked_at IS NULL AND expires_at>now() AND (user_id IS NULL OR user_id=$2) FOR UPDATE`, oldTokenHash, userID).Scan(&sessionID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return models.AuthSession{}, err
		}
	}
	if sessionID != "" {
		if err = s.mergeGuestVotes(ctx, tx, sessionID, userID); err != nil {
			return models.AuthSession{}, err
		}
		if err = s.mergeGuestCheckins(ctx, tx, sessionID, userID); err != nil {
			return models.AuthSession{}, err
		}
		_, err = tx.ExecContext(ctx, `UPDATE sessions SET user_id=$1,token_hash=$2,expires_at=now()+interval '30 days',revoked_at=NULL,last_used_at=now() WHERE id=$3`, userID, newTokenHash, sessionID)
	} else {
		sessionID, err = randomID()
		if err != nil {
			return models.AuthSession{}, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO sessions(id,user_id,token_hash,expires_at) VALUES($1,$2,$3,now()+interval '30 days')`, sessionID, userID, newTokenHash)
	}
	if err != nil {
		return models.AuthSession{}, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE users SET last_login_at=now() WHERE id=$1`, userID); err != nil {
		return models.AuthSession{}, err
	}
	var result models.AuthSession
	var createdAt, lastUsed, expires time.Time
	err = tx.QueryRowContext(ctx, `SELECT s.id::text,u.id::text,u.name,u.email,u.role,true,s.created_at,s.last_used_at,s.expires_at FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.id=$1`, sessionID).Scan(&result.ID, &result.UserID, &result.Name, &result.Email, &result.Role, &result.EmailVerified, &createdAt, &lastUsed, &expires)
	if err != nil {
		return models.AuthSession{}, err
	}
	result.CreatedAt = createdAt.UTC().Format(time.RFC3339)
	result.LastUsedAt = lastUsed.UTC().Format(time.RFC3339)
	result.ExpiresAt = expires.UTC().Format(time.RFC3339)
	return result, tx.Commit()
}

type guestVote struct{ id, eventID, songID string }

func (s *Store) mergeGuestVotes(ctx context.Context, tx *sql.Tx, sessionID, userID string) error {
	rows, err := tx.QueryContext(ctx, `SELECT id::text,event_id::text,song_id::text FROM votes WHERE session_id=$1 AND source='real' AND user_id IS NULL AND is_active ORDER BY created_at,id FOR UPDATE`, sessionID)
	if err != nil {
		return err
	}
	guest := []guestVote{}
	for rows.Next() {
		var v guestVote
		if err = rows.Scan(&v.id, &v.eventID, &v.songID); err != nil {
			rows.Close()
			return err
		}
		guest = append(guest, v)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	byEvent := map[string][]guestVote{}
	for _, v := range guest {
		byEvent[v.eventID] = append(byEvent[v.eventID], v)
	}
	for eventID, votes := range byEvent {
		deactivated := false
		var lockedEventID string
		if err = tx.QueryRowContext(ctx, `SELECT id::text FROM events WHERE id=$1 FOR UPDATE`, eventID).Scan(&lockedEventID); err != nil { return err }
		var maxVotes int
		if err = tx.QueryRowContext(ctx, `SELECT max_votes_per_user FROM events WHERE id=$1`, eventID).Scan(&maxVotes); err != nil {
			return err
		}
		rows, err = tx.QueryContext(ctx, `SELECT id::text,song_id::text FROM votes WHERE event_id=$1 AND user_id=$2 AND source='real' AND is_active ORDER BY created_at,id FOR UPDATE`, eventID, userID)
		if err != nil {
			return err
		}
		type existingVote struct{ id, song string }
		owned := []existingVote{}
		for rows.Next() {
			var v existingVote
			if err = rows.Scan(&v.id, &v.song); err != nil {
				rows.Close()
				return err
			}
			owned = append(owned, v)
		}
		if err = rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		for _, v := range votes {
			duplicate := false
			for _, prior := range owned {
				if prior.song == v.songID {
					duplicate = true
					break
				}
			}
			action := "merged"
			if duplicate || len(owned) >= maxVotes {
				deactivated = true
				action = "deactivated"
				if _, err = tx.ExecContext(ctx, `UPDATE votes SET is_active=false,updated_at=now() WHERE id=$1`, v.id); err != nil {
					return err
				}
			} else {
				if _, err = tx.ExecContext(ctx, `UPDATE votes SET user_id=$1,updated_at=now() WHERE id=$2`, userID, v.id); err != nil {
					return err
				}
				owned = append(owned, existingVote{id: v.id, song: v.songID})
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO vote_history(vote_id,event_id,new_song_id,session_id,user_id,source,action) VALUES($1,$2,$3,$4,$5,'real',$6)`, v.id, eventID, v.songID, sessionID, userID, action); err != nil {
				return err
			}
		}
		if deactivated {
			show, e := loadShow(ctx,tx,eventID); if e != nil { return e }
			payload,_:=json.Marshal(map[string]any{"show":show,"source":"real","reason":"account_merge"})
			if _,e=appendActivity(ctx,tx,eventID,"vote.changed","real",payload,time.Now().UTC());e!=nil{return e}
		}
	}
	return nil
}

func (s *Store) mergeGuestCheckins(ctx context.Context,tx *sql.Tx,sessionID,userID string) error {
	rows,err:=tx.QueryContext(ctx,`SELECT DISTINCT event_id::text FROM checkins WHERE session_id=$1 AND user_id IS NULL`,sessionID)
	if err!=nil{return err}
	eventIDs:=[]string{}
	for rows.Next(){var eventID string;if err=rows.Scan(&eventID);err!=nil{rows.Close();return err};eventIDs=append(eventIDs,eventID)}
	if err=rows.Err();err!=nil{rows.Close();return err};rows.Close()
	if _,err=tx.ExecContext(ctx,`DELETE FROM checkins guest USING checkins owned WHERE guest.session_id=$1 AND guest.user_id IS NULL AND owned.event_id=guest.event_id AND owned.user_id=$2`,sessionID,userID);err!=nil{return err}
	if _,err=tx.ExecContext(ctx,`UPDATE checkins SET user_id=$1 WHERE session_id=$2 AND user_id IS NULL`,userID,sessionID);err!=nil{return err}
	for _,eventID:=range eventIDs{show,e:=loadShow(ctx,tx,eventID);if e!=nil{return e};payload,_:=json.Marshal(map[string]any{"show":show,"source":"system","reason":"account_merge"});if _,e=appendActivity(ctx,tx,eventID,"event.updated","system",payload,time.Now().UTC());e!=nil{return e}}
	return nil
}

func (s *Store) AuthSessionByToken(ctx context.Context, tokenHash []byte) (models.AuthSession, error) {
	var result models.AuthSession
	var userID, name, email, role sql.NullString
	var verified sql.NullBool
	var createdAt, lastUsed, expires time.Time
	err := s.DB.QueryRowContext(ctx, `UPDATE sessions s SET last_used_at=now() WHERE s.token_hash=$1 AND s.revoked_at IS NULL AND s.expires_at>now() RETURNING s.id::text,s.user_id::text,(SELECT u.name FROM users u WHERE u.id=s.user_id),(SELECT u.email FROM users u WHERE u.id=s.user_id),(SELECT u.role FROM users u WHERE u.id=s.user_id),(SELECT u.email_verified_at IS NOT NULL FROM users u WHERE u.id=s.user_id),s.created_at,s.last_used_at,s.expires_at`, tokenHash).Scan(&result.ID, &userID, &name, &email, &role, &verified, &createdAt, &lastUsed, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return models.AuthSession{}, ErrNotFound
	}
	if err != nil {
		return models.AuthSession{}, err
	}
	result.UserID, result.Name, result.Email, result.Role = userID.String, name.String, email.String, role.String
	result.EmailVerified = verified.Bool
	result.CreatedAt = createdAt.UTC().Format(time.RFC3339)
	result.LastUsedAt = lastUsed.UTC().Format(time.RFC3339)
	result.ExpiresAt = expires.UTC().Format(time.RFC3339)
	if result.UserID != "" {
		var active bool
		if err = s.DB.QueryRowContext(ctx, `SELECT status='active' AND email_verified_at IS NOT NULL FROM users WHERE id=$1`, result.UserID).Scan(&active); err != nil || !active {
			return models.AuthSession{}, ErrNotFound
		}
	}
	return result, nil
}

func (s *Store) RevokeSessionByToken(ctx context.Context, tokenHash []byte) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE sessions SET revoked_at=now() WHERE token_hash=$1 AND revoked_at IS NULL`, tokenHash)
	return err
}

func (s *Store) ListSessions(ctx context.Context, userID, currentID string) ([]models.SessionSummary, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id::text,created_at,last_used_at,(id=$2) FROM sessions WHERE user_id=$1 AND revoked_at IS NULL AND expires_at>now() ORDER BY last_used_at DESC`, userID, currentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.SessionSummary{}
	for rows.Next() {
		var v models.SessionSummary
		var created, lastUsed time.Time
		if err = rows.Scan(&v.ID, &created, &lastUsed, &v.Current); err != nil {
			return nil, err
		}
		v.CreatedAt = created.UTC().Format(time.RFC3339)
		v.LastUsed = lastUsed.UTC().Format(time.RFC3339)
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) RevokeUserSession(ctx context.Context, userID, sessionID string) error {
	result, err := s.DB.ExecContext(ctx, `UPDATE sessions SET revoked_at=now() WHERE id=$1 AND user_id=$2 AND revoked_at IS NULL`, sessionID, userID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UpdateProfile(ctx context.Context, userID, name string) (models.AuthUser, error) {
	var result models.AuthUser
	var verified sql.NullTime
	err := s.DB.QueryRowContext(ctx, `UPDATE users SET name=$1,updated_at=now() WHERE id=$2 AND status='active' RETURNING id::text,name,email,role,email_verified_at`, name, userID).Scan(&result.ID, &result.Name, &result.Email, &result.Role, &verified)
	if errors.Is(err, sql.ErrNoRows) {
		return result, ErrNotFound
	}
	result.EmailVerified = verified.Valid
	return result, err
}

func (s *Store) CreatePasswordReset(ctx context.Context, normalizedEmail string, tokenHash []byte) (string, bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback()
	var id, email string
	err = tx.QueryRowContext(ctx, `SELECT id::text,email FROM users WHERE email_normalized=$1 AND status='active' AND email_verified_at IS NOT NULL FOR UPDATE`, normalizedEmail).Scan(&id, &email)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, tx.Commit()
	}
	if err != nil {
		return "", false, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE auth_tokens SET consumed_at=now() WHERE user_id=$1 AND purpose='password_reset' AND consumed_at IS NULL`, id); err != nil {
		return "", false, err
	}
	tokenID, err := randomID()
	if err != nil {
		return "", false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO auth_tokens(id,user_id,token_hash,purpose,expires_at) VALUES($1,$2,$3,'password_reset',now()+interval '1 hour')`, tokenID, id, tokenHash); err != nil {
		return "", false, err
	}
	return email, true, tx.Commit()
}

func (s *Store) ResetPassword(ctx context.Context, tokenHash, passwordHash []byte) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var tokenID, userID string
	err = tx.QueryRowContext(ctx, `SELECT id::text,user_id::text FROM auth_tokens WHERE token_hash=$1 AND purpose='password_reset' AND consumed_at IS NULL AND expires_at>now() FOR UPDATE`, tokenHash).Scan(&tokenID, &userID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInvalid
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE users SET password_hash=$1,updated_at=now() WHERE id=$2 AND status='active' AND email_verified_at IS NOT NULL`, string(passwordHash), userID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE auth_tokens SET consumed_at=now() WHERE user_id=$1 AND purpose='password_reset' AND consumed_at IS NULL`, userID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE sessions SET revoked_at=now() WHERE user_id=$1 AND revoked_at IS NULL`, userID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) CreateEmailChange(ctx context.Context, userID, normalizedEmail string, tokenHash []byte) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var exists bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE email_normalized=$1)`, normalizedEmail).Scan(&exists); err != nil {
		return false, err
	}
	if exists {
		return false, tx.Commit()
	}
	if _, err = tx.ExecContext(ctx, `UPDATE auth_tokens SET consumed_at=now() WHERE user_id=$1 AND purpose='change_email' AND consumed_at IS NULL`, userID); err != nil {
		return false, err
	}
	id, err := randomID()
	if err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO auth_tokens(id,user_id,token_hash,purpose,pending_email,expires_at) VALUES($1,$2,$3,'change_email',$4,now()+interval '24 hours')`, id, userID, tokenHash, normalizedEmail); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func (s *Store) ConfirmEmailChange(ctx context.Context, tokenHash []byte) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var tokenID, userID, email string
	err = tx.QueryRowContext(ctx, `SELECT id::text,user_id::text,pending_email FROM auth_tokens WHERE token_hash=$1 AND purpose='change_email' AND consumed_at IS NULL AND expires_at>now() FOR UPDATE`, tokenHash).Scan(&tokenID, &userID, &email)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInvalid
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE users SET email=$1,email_normalized=$1,email_verified_at=now(),updated_at=now() WHERE id=$2`, email, userID); err != nil {
		return ErrInvalid
	}
	if _, err = tx.ExecContext(ctx, `UPDATE auth_tokens SET consumed_at=now() WHERE id=$1`, tokenID); err != nil {
		return err
	}
	return tx.Commit()
}
