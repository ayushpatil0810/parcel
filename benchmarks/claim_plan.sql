-- Run this fixture against a freshly migrated disposable database.
BEGIN;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM taskforge.jobs) THEN
        RAISE EXCEPTION 'claim plan fixture requires an empty database';
    END IF;
END
$$;

INSERT INTO taskforge.jobs (type, payload, status, attempts, completed_at)
SELECT 'noop', '{}', 'succeeded', 1, statement_timestamp()
FROM generate_series(1, 20000);

INSERT INTO taskforge.jobs (queue, type, payload, priority, run_at)
SELECT 'default', 'noop', '{}', n % 10, statement_timestamp() - interval '1 minute'
FROM generate_series(1, 200) AS n;

INSERT INTO taskforge.jobs (queue, type, payload, priority, run_at)
SELECT 'other', 'noop', '{}', n % 10, statement_timestamp() + interval '1 hour'
FROM generate_series(1, 100) AS n;

ANALYZE taskforge.jobs;

EXPLAIN (ANALYZE, BUFFERS)
SELECT id FROM taskforge.jobs
WHERE status = 'pending'
    AND queue = ANY(ARRAY['default']::text[])
    AND run_at <= statement_timestamp()
    AND attempts < max_attempts
    AND cancel_requested_at IS NULL
ORDER BY priority DESC, run_at, created_at, id
LIMIT 1 FOR UPDATE SKIP LOCKED;

ROLLBACK;
