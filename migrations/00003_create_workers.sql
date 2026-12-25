-- +goose Up
CREATE TABLE taskforge.workers (
    id UUID PRIMARY KEY,
    queues TEXT[] NOT NULL CHECK (cardinality(queues) BETWEEN 1 AND 64 AND array_position(queues, NULL) IS NULL),
    concurrency INTEGER NOT NULL CHECK (concurrency BETWEEN 1 AND 256),
    started_at TIMESTAMPTZ NOT NULL DEFAULT statement_timestamp(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT statement_timestamp()
);

CREATE INDEX workers_started_idx ON taskforge.workers (started_at DESC, id DESC);

-- +goose Down
DROP TABLE taskforge.workers;
