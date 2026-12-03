package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"setlist/api/internal/models"
)

func (s *Store) PromoteAdminEmail(ctx context.Context, email string) error {
	result, err := s.DB.ExecContext(ctx, `UPDATE users SET role='admin',updated_at=now() WHERE email_normalized=lower(btrim($1)) AND status='active' AND email_verified_at IS NOT NULL`, email)
	if err != nil { return err }
	n, err := result.RowsAffected()
	if err != nil { return err }
	if n != 1 { return ErrNotFound }
	return nil
}

func (s *Store) UpdateEventSettings(ctx context.Context, slug string, settings models.AdminEventSettings) (models.Show, error) {
	if settings.VotingStatus != "open" && settings.VotingStatus != "paused" && settings.VotingStatus != "closed" { return models.Show{}, ErrInvalid }
	if settings.MaxVotesPerUser < 1 || settings.MaxVotesPerUser > 100 { return models.Show{}, ErrInvalid }
	if settings.CheckinVisibility != "anonymous" && settings.CheckinVisibility != "public" { return models.Show{}, ErrInvalid }
	if settings.CheckinRetentionDays < 1 || settings.CheckinRetentionDays > 3650 || settings.CheckinCooldown < 0 || settings.CheckinCooldown > 86400 { return models.Show{}, ErrInvalid }
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil { return models.Show{}, err }
	defer tx.Rollback()
	var eventID string
	err = tx.QueryRowContext(ctx, `UPDATE events SET voting_status=$1,max_votes_per_user=$2,allow_vote_change=$3,checkin_enabled=$4,checkin_visibility=$5,checkin_retention_days=$6,checkin_cooldown_seconds=$7,updated_at=now() WHERE slug=$8 RETURNING id::text`, settings.VotingStatus, settings.MaxVotesPerUser, settings.AllowVoteChange, settings.CheckinEnabled, settings.CheckinVisibility, settings.CheckinRetentionDays, settings.CheckinCooldown, slug).Scan(&eventID)
	if errors.Is(err, sql.ErrNoRows) { return models.Show{}, ErrNotFound }
	if err != nil { return models.Show{}, err }
	show, err := loadShow(ctx, tx, eventID)
	if err != nil { return models.Show{}, err }
	payload, _ := json.Marshal(map[string]any{"show":show,"source":"system"})
	if _, err = appendActivity(ctx, tx, eventID, "event.updated", "system", payload, time.Now().UTC()); err != nil { return models.Show{}, err }
	if err = tx.Commit(); err != nil { return models.Show{}, err }
	return show, nil
}
