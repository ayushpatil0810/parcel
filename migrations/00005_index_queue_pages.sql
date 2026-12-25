-- +goose Up
CREATE INDEX jobs_queue_idx ON taskforge.jobs (queue);

-- +goose Down
DROP INDEX taskforge.jobs_queue_idx;
