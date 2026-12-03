ALTER TABLE users ADD COLUMN email_normalized TEXT;
ALTER TABLE users ADD COLUMN email_verified_at TIMESTAMPTZ;
ALTER TABLE users ADD COLUMN suspended_at TIMESTAMPTZ;
ALTER TABLE users DROP CONSTRAINT users_status_check;
ALTER TABLE users ADD CONSTRAINT users_status_check CHECK (status IN ('pending','active','suspended','disabled'));
UPDATE users SET email_normalized=lower(btrim(email)) WHERE email IS NOT NULL;
CREATE UNIQUE INDEX users_email_normalized_uq ON users(email_normalized) WHERE email_normalized IS NOT NULL;

ALTER TABLE votes ADD COLUMN is_active BOOLEAN NOT NULL DEFAULT true;
DROP INDEX votes_real_event_session_song_uq;
DROP INDEX votes_real_event_user_song_uq;
DROP INDEX votes_sim_event_actor_song_uq;
CREATE UNIQUE INDEX votes_real_event_session_song_uq
    ON votes(event_id, session_id, song_id) WHERE source='real' AND user_id IS NULL AND is_active;
CREATE UNIQUE INDEX votes_real_event_user_song_uq
    ON votes(event_id, user_id, song_id) WHERE source='real' AND user_id IS NOT NULL AND is_active;
CREATE UNIQUE INDEX votes_sim_event_actor_song_uq
    ON votes(event_id, simulated_actor_id, song_id) WHERE source='simulated' AND is_active;

ALTER TABLE vote_history DROP CONSTRAINT vote_history_action_check;
ALTER TABLE vote_history ADD CONSTRAINT vote_history_action_check
    CHECK (action IN ('created', 'changed', 'merged', 'deactivated'));

ALTER TABLE checkins ADD COLUMN user_id UUID REFERENCES users(id) ON DELETE RESTRICT;
CREATE UNIQUE INDEX checkins_event_user_uq ON checkins(event_id,user_id) WHERE user_id IS NOT NULL;

CREATE TABLE auth_tokens (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash BYTEA NOT NULL UNIQUE,
    purpose TEXT NOT NULL CHECK (purpose IN ('verify_email','password_reset','change_email')),
    pending_email TEXT,
    expires_at TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX auth_tokens_user_purpose_idx ON auth_tokens(user_id,purpose,created_at DESC);
CREATE INDEX auth_tokens_expiry_idx ON auth_tokens(expires_at) WHERE consumed_at IS NULL;

CREATE TABLE auth_rate_limits (
    scope TEXT NOT NULL,
    subject_hash BYTEA NOT NULL,
    window_started_at TIMESTAMPTZ NOT NULL,
    attempts INTEGER NOT NULL CHECK (attempts >= 1),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY(scope,subject_hash)
);
CREATE INDEX auth_rate_limits_updated_idx ON auth_rate_limits(updated_at);
