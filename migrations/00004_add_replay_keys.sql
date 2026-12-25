-- +goose Up
ALTER TABLE taskforge.jobs
    ADD COLUMN replay_request_key TEXT CHECK (char_length(replay_request_key) BETWEEN 1 AND 128),
    ADD COLUMN replay_fingerprint TEXT CHECK (replay_fingerprint COLLATE "C" ~ '^[0-9a-f]{64}$'),
    ADD CONSTRAINT jobs_replay_request_check CHECK (
        (replay_request_key IS NULL AND replay_fingerprint IS NULL)
        OR (replay_request_key IS NOT NULL AND replay_fingerprint IS NOT NULL
            AND replay_of IS NOT NULL AND idempotency_key IS NULL)
    );

CREATE UNIQUE INDEX jobs_replay_request_idx ON taskforge.jobs (replay_of, replay_request_key)
    WHERE replay_request_key IS NOT NULL;

-- +goose Down
DROP INDEX taskforge.jobs_replay_request_idx;
ALTER TABLE taskforge.jobs
    DROP CONSTRAINT jobs_replay_request_check,
    DROP COLUMN replay_fingerprint,
    DROP COLUMN replay_request_key;
