-- +goose Up
CREATE TABLE taskforge.jobs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    queue TEXT NOT NULL DEFAULT 'default' CHECK (queue COLLATE "C" ~ '^[A-Za-z0-9_.-]{1,64}$'),
    type TEXT NOT NULL CHECK (type COLLATE "C" ~ '^[A-Za-z0-9_.-]{1,64}$'),
    payload JSONB NOT NULL CHECK (jsonb_typeof(payload) = 'object'),
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'running', 'succeeded', 'dead_letter', 'cancelled')),
    priority INTEGER NOT NULL DEFAULT 5 CHECK (priority BETWEEN 0 AND 9),
    run_at TIMESTAMPTZ NOT NULL DEFAULT statement_timestamp(),
    attempts INTEGER NOT NULL DEFAULT 0,
    max_attempts INTEGER NOT NULL DEFAULT 3 CHECK (max_attempts BETWEEN 1 AND 25),
    timeout_seconds INTEGER NOT NULL DEFAULT 60 CHECK (timeout_seconds BETWEEN 1 AND 3600),
    lease_token UUID,
    lease_expires_at TIMESTAMPTZ,
    worker_id UUID,
    cancel_requested_at TIMESTAMPTZ,
    result JSONB,
    last_error TEXT CHECK (octet_length(last_error) <= 2048),
    created_at TIMESTAMPTZ NOT NULL DEFAULT statement_timestamp(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT statement_timestamp(),
    completed_at TIMESTAMPTZ,
    idempotency_key TEXT CHECK (char_length(idempotency_key) BETWEEN 1 AND 128),
    request_fingerprint TEXT CHECK (request_fingerprint COLLATE "C" ~ '^[0-9a-f]{64}$'),
    replay_of UUID REFERENCES taskforge.jobs (id),
    CHECK (attempts BETWEEN 0 AND max_attempts),
    CHECK (status <> 'pending' OR attempts < max_attempts),
    CHECK (
        (status = 'running' AND lease_token IS NOT NULL AND lease_expires_at IS NOT NULL
            AND worker_id IS NOT NULL AND attempts > 0)
        OR (status <> 'running' AND lease_token IS NULL AND lease_expires_at IS NULL
            AND worker_id IS NULL)
    ),
    CHECK ((status IN ('succeeded', 'dead_letter', 'cancelled')) = (completed_at IS NOT NULL)),
    CHECK (status IN ('running', 'cancelled') OR cancel_requested_at IS NULL),
    CHECK (status = 'succeeded' OR result IS NULL),
    CHECK ((idempotency_key IS NULL) = (request_fingerprint IS NULL))
);

CREATE UNIQUE INDEX jobs_idempotency_idx ON taskforge.jobs (queue, idempotency_key)
    WHERE idempotency_key IS NOT NULL;
CREATE INDEX jobs_claim_idx ON taskforge.jobs (queue, priority DESC, run_at, created_at, id)
    WHERE status = 'pending';
CREATE INDEX jobs_expiring_lease_idx ON taskforge.jobs (lease_expires_at)
    WHERE status = 'running';
CREATE INDEX jobs_list_idx ON taskforge.jobs (created_at DESC, id DESC);

CREATE TABLE taskforge.job_attempts (
    job_id UUID NOT NULL REFERENCES taskforge.jobs (id),
    attempt_number INTEGER NOT NULL CHECK (attempt_number BETWEEN 1 AND 25),
    lease_token UUID NOT NULL UNIQUE,
    worker_id UUID NOT NULL,
    started_at TIMESTAMPTZ NOT NULL DEFAULT statement_timestamp(),
    finished_at TIMESTAMPTZ,
    outcome TEXT NOT NULL DEFAULT 'running'
        CHECK (outcome IN ('running', 'succeeded', 'retry', 'dead_letter', 'cancelled', 'lease_expired')),
    error_summary TEXT CHECK (octet_length(error_summary) <= 2048),
    PRIMARY KEY (job_id, attempt_number),
    CHECK ((outcome = 'running') = (finished_at IS NULL))
);

CREATE UNIQUE INDEX job_attempts_current_idx ON taskforge.job_attempts (job_id)
    WHERE outcome = 'running';

-- +goose Down
DROP TABLE taskforge.job_attempts;
DROP TABLE taskforge.jobs;
