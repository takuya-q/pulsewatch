CREATE TABLE users (
    id BIGSERIAL PRIMARY KEY,
    email TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    status_slug TEXT NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE monitors (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    url TEXT NOT NULL,
    interval_sec INT NOT NULL DEFAULT 60 CHECK (interval_sec BETWEEN 10 AND 3600),
    timeout_ms INT NOT NULL DEFAULT 5000 CHECK (timeout_ms BETWEEN 500 AND 30000),
    expected_status INT NOT NULL DEFAULT 200 CHECK (expected_status BETWEEN 100 AND 599),
    failure_threshold INT NOT NULL DEFAULT 2 CHECK (failure_threshold BETWEEN 1 AND 10),
    webhook_url TEXT,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    is_public BOOLEAN NOT NULL DEFAULT TRUE,
    status TEXT NOT NULL DEFAULT 'unknown' CHECK (status IN ('unknown', 'up', 'down')),
    consecutive_failures INT NOT NULL DEFAULT 0 CHECK (consecutive_failures >= 0),
    last_checked_at TIMESTAMPTZ,
    next_check_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_monitors_user_id ON monitors (user_id);
CREATE INDEX idx_monitors_due ON monitors (next_check_at) WHERE is_active = TRUE;
CREATE INDEX idx_monitors_public ON monitors (user_id) WHERE is_public = TRUE AND is_active = TRUE;

CREATE TABLE check_results (
    id BIGSERIAL PRIMARY KEY,
    monitor_id BIGINT NOT NULL REFERENCES monitors(id) ON DELETE CASCADE,
    ok BOOLEAN NOT NULL,
    status_code INT,
    latency_ms INT NOT NULL CHECK (latency_ms >= 0),
    error_message TEXT,
    checked_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_check_results_monitor_time ON check_results (monitor_id, checked_at DESC);

CREATE TABLE incidents (
    id BIGSERIAL PRIMARY KEY,
    monitor_id BIGINT NOT NULL REFERENCES monitors(id) ON DELETE CASCADE,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    resolved_at TIMESTAMPTZ,
    initial_error TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_incidents_monitor_started ON incidents (monitor_id, started_at DESC);
CREATE UNIQUE INDEX uq_incidents_open_monitor ON incidents (monitor_id) WHERE resolved_at IS NULL;
