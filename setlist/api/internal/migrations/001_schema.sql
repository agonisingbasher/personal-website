CREATE TABLE users (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 120),
    email TEXT UNIQUE,
    password_hash TEXT,
    role TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('user', 'admin', 'super_admin')),
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended', 'disabled')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_login_at TIMESTAMPTZ
);

CREATE TABLE events (
    id UUID PRIMARY KEY,
    slug TEXT NOT NULL UNIQUE,
    artist TEXT NOT NULL,
    city TEXT NOT NULL,
    starts_at TIMESTAMPTZ NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('confirmed', 'soon')),
    genre TEXT NOT NULL,
    voting_status TEXT NOT NULL DEFAULT 'open' CHECK (voting_status IN ('open', 'paused', 'closed')),
    voting_starts_at TIMESTAMPTZ,
    voting_ends_at TIMESTAMPTZ,
    max_votes_per_user INTEGER NOT NULL DEFAULT 1 CHECK (max_votes_per_user BETWEEN 1 AND 100),
    allow_vote_change BOOLEAN NOT NULL DEFAULT false,
    checkin_enabled BOOLEAN NOT NULL DEFAULT true,
    checkin_visibility TEXT NOT NULL DEFAULT 'anonymous' CHECK (checkin_visibility IN ('anonymous', 'public')),
    checkin_retention_days INTEGER NOT NULL DEFAULT 30 CHECK (checkin_retention_days BETWEEN 1 AND 3650),
    checkin_cooldown_seconds INTEGER NOT NULL DEFAULT 3600 CHECK (checkin_cooldown_seconds BETWEEN 0 AND 86400),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (voting_ends_at IS NULL OR voting_starts_at IS NULL OR voting_ends_at > voting_starts_at)
);

CREATE TABLE songs (
    id UUID PRIMARY KEY,
    slug TEXT NOT NULL UNIQUE,
    title TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE event_songs (
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE RESTRICT,
    song_id UUID NOT NULL REFERENCES songs(id) ON DELETE RESTRICT,
    display_order INTEGER NOT NULL CHECK (display_order >= 0),
    is_active BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (event_id, song_id),
    UNIQUE (event_id, display_order)
);

CREATE TABLE sessions (
    id UUID PRIMARY KEY,
    user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    token_hash BYTEA NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX sessions_user_id_idx ON sessions(user_id) WHERE user_id IS NOT NULL;

CREATE TABLE simulator_agents (
    id UUID PRIMARY KEY,
    label TEXT NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE votes (
    id UUID PRIMARY KEY,
    event_id UUID NOT NULL,
    song_id UUID NOT NULL,
    session_id UUID REFERENCES sessions(id) ON DELETE RESTRICT,
    user_id UUID REFERENCES users(id) ON DELETE RESTRICT,
    simulated_actor_id UUID REFERENCES simulator_agents(id) ON DELETE RESTRICT,
    source TEXT NOT NULL CHECK (source IN ('real', 'simulated')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (event_id, song_id) REFERENCES event_songs(event_id, song_id) ON DELETE RESTRICT,
    CHECK (
        (source = 'real' AND session_id IS NOT NULL AND simulated_actor_id IS NULL) OR
        (source = 'simulated' AND session_id IS NULL AND user_id IS NULL AND simulated_actor_id IS NOT NULL)
    )
);
CREATE UNIQUE INDEX votes_real_event_session_song_uq
    ON votes(event_id, session_id, song_id) WHERE source = 'real' AND user_id IS NULL;
CREATE UNIQUE INDEX votes_real_event_user_song_uq
    ON votes(event_id, user_id, song_id) WHERE source = 'real' AND user_id IS NOT NULL;
CREATE UNIQUE INDEX votes_sim_event_actor_song_uq
    ON votes(event_id, simulated_actor_id, song_id) WHERE source = 'simulated';
CREATE INDEX votes_event_source_idx ON votes(event_id, source);
CREATE INDEX votes_event_session_idx ON votes(event_id, session_id) WHERE source = 'real';
CREATE INDEX votes_event_user_idx ON votes(event_id, user_id) WHERE source = 'real' AND user_id IS NOT NULL;
CREATE INDEX votes_event_actor_idx ON votes(event_id, simulated_actor_id) WHERE source = 'simulated';

CREATE TABLE vote_history (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    vote_id UUID NOT NULL,
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE RESTRICT,
    old_song_id UUID,
    new_song_id UUID NOT NULL,
    session_id UUID REFERENCES sessions(id) ON DELETE RESTRICT,
    user_id UUID REFERENCES users(id) ON DELETE RESTRICT,
    simulated_actor_id UUID REFERENCES simulator_agents(id) ON DELETE RESTRICT,
    source TEXT NOT NULL CHECK (source IN ('real', 'simulated')),
    action TEXT NOT NULL CHECK (action IN ('created', 'changed')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (event_id, old_song_id) REFERENCES event_songs(event_id, song_id) ON DELETE RESTRICT,
    FOREIGN KEY (event_id, new_song_id) REFERENCES event_songs(event_id, song_id) ON DELETE RESTRICT
);
CREATE INDEX vote_history_event_created_idx ON vote_history(event_id, created_at DESC);
CREATE INDEX vote_history_vote_id_idx ON vote_history(vote_id, created_at DESC);

CREATE TABLE checkins (
    id UUID PRIMARY KEY,
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE RESTRICT,
    session_id UUID NOT NULL REFERENCES sessions(id) ON DELETE RESTRICT,
    vibe TEXT NOT NULL CHECK (vibe IN ('rock', 'eletronico', 'mpb', 'indie')),
    display_name TEXT,
    source TEXT NOT NULL DEFAULT 'real' CHECK (source IN ('real', 'simulated')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (event_id, session_id),
    CHECK (display_name IS NULL OR length(btrim(display_name)) BETWEEN 1 AND 60)
);
CREATE INDEX checkins_event_created_idx ON checkins(event_id, created_at DESC);

CREATE TABLE event_activity (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE RESTRICT,
    kind TEXT NOT NULL CHECK (kind IN ('vote.created', 'vote.changed', 'checkin.created', 'simulator.cleared')),
    source TEXT NOT NULL CHECK (source IN ('real', 'simulated', 'system')),
    payload JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX event_activity_replay_idx ON event_activity(event_id, id);
CREATE INDEX event_activity_retention_idx ON event_activity(created_at);

CREATE TABLE outbox_events (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    activity_id BIGINT NOT NULL UNIQUE REFERENCES event_activity(id) ON DELETE CASCADE,
    attempts INTEGER NOT NULL DEFAULT 0,
    available_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX outbox_pending_idx ON outbox_events(available_at, id) WHERE published_at IS NULL;

CREATE TABLE simulator_settings (
    singleton BOOLEAN PRIMARY KEY DEFAULT true CHECK (singleton),
    enabled BOOLEAN NOT NULL DEFAULT false,
    min_interval_seconds INTEGER NOT NULL DEFAULT 20 CHECK (min_interval_seconds BETWEEN 1 AND 86400),
    max_interval_seconds INTEGER NOT NULL DEFAULT 90 CHECK (max_interval_seconds BETWEEN min_interval_seconds AND 86400),
    max_votes_per_hour INTEGER NOT NULL DEFAULT 30 CHECK (max_votes_per_hour BETWEEN 1 AND 10000),
    eligible JSONB NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(eligible) = 'array'),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO simulator_settings(singleton) VALUES (true);
