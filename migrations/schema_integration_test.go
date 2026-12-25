//go:build integration

package migrations_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"parcel/internal/testpostgres"
	"parcel/migrations"
)

func TestSchemaConstraints(t *testing.T) {
	pool := testpostgres.New(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	var id string
	if err := pool.QueryRow(ctx,
		`INSERT INTO parcel.jobs (type, payload) VALUES ('report', '{}') RETURNING id::text`,
	).Scan(&id); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name string
		sql  string
	}{
		{"payload object", `UPDATE parcel.jobs SET payload = '[]' WHERE id = $1::text::uuid`},
		{"priority range", `UPDATE parcel.jobs SET priority = 10 WHERE id = $1::text::uuid`},
		{"retry budget", `UPDATE parcel.jobs SET attempts = max_attempts WHERE id = $1::text::uuid`},
		{"required lease", `UPDATE parcel.jobs SET status = 'running' WHERE id = $1::text::uuid`},
		{"partial lease", `UPDATE parcel.jobs SET lease_token = gen_random_uuid() WHERE id = $1::text::uuid`},
		{"terminal timestamp", `UPDATE parcel.jobs SET status = 'succeeded' WHERE id = $1::text::uuid`},
		{"idempotency fingerprint", `UPDATE parcel.jobs SET idempotency_key = 'key' WHERE id = $1::text::uuid`},
		{"attempt timestamp", `INSERT INTO parcel.job_attempts
			(job_id, attempt_number, lease_token, worker_id, outcome)
			VALUES ($1::text::uuid, 1, gen_random_uuid(), gen_random_uuid(), 'succeeded')`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := pool.Exec(ctx, tt.sql, id)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.SQLState() != "23514" {
				t.Fatalf("expected check violation, got %v", err)
			}
		})
	}
}

func TestSchemaMigrationsReapplyAfterRollback(t *testing.T) {
	pool := testpostgres.New(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	db := stdlib.OpenDB(*pool.Config().ConnConfig)
	defer db.Close()
	provider := migrationProvider(t, db)
	rolledBack, err := provider.DownTo(ctx, 0)
	if err != nil || int64(len(rolledBack)) != migrations.SchemaVersion {
		t.Fatalf("rollback applied %d versions, error = %v", len(rolledBack), err)
	}
	var schemaExists bool
	if err := db.QueryRowContext(ctx, `
		SELECT to_regnamespace('parcel') IS NOT NULL OR to_regnamespace('taskforge') IS NOT NULL
	`).Scan(&schemaExists); err != nil {
		t.Fatal(err)
	}
	if schemaExists {
		t.Fatal("queue schema still exists after rollback")
	}
	reapplied, err := migrations.Apply(ctx, db)
	if err != nil || reapplied != len(rolledBack) {
		t.Fatalf("reapplied %d versions, want %d, error = %v", reapplied, len(rolledBack), err)
	}
}

func TestSchemaRenamePreservesVersionFiveData(t *testing.T) {
	pool := testpostgres.New(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	db := stdlib.OpenDB(*pool.Config().ConnConfig)
	defer db.Close()
	provider := migrationProvider(t, db)
	if _, err := provider.DownTo(ctx, 5); err != nil {
		t.Fatal(err)
	}

	var jobID, workerID string
	err := db.QueryRowContext(ctx, `
		WITH job AS (
			INSERT INTO taskforge.jobs (type, payload, status, attempts, result, completed_at)
			VALUES ('report', '{"input":42}', 'succeeded', 1, '{"output":43}', statement_timestamp())
			RETURNING id
		), worker AS (
			INSERT INTO taskforge.workers (id, queues, concurrency)
			VALUES (gen_random_uuid(), ARRAY['default'], 1)
			RETURNING id
		)
		INSERT INTO taskforge.job_attempts
			(job_id, attempt_number, lease_token, worker_id, finished_at, outcome)
		SELECT job.id, 1, gen_random_uuid(), worker.id, statement_timestamp(), 'succeeded'
		FROM job CROSS JOIN worker
		RETURNING job_id::text, worker_id::text
	`).Scan(&jobID, &workerID)
	if err != nil {
		t.Fatal(err)
	}

	if applied, err := migrations.Apply(ctx, db); err != nil || applied != int(migrations.SchemaVersion-5) {
		t.Fatalf("upgrade applied %d versions, error = %v", applied, err)
	}
	if applied, err := migrations.Apply(ctx, db); err != nil || applied != 0 {
		t.Fatalf("second migration applied %d versions, error = %v", applied, err)
	}

	var dataPreserved, legacySchemaExists bool
	err = db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM parcel.jobs j
			JOIN parcel.job_attempts a ON a.job_id = j.id
			JOIN parcel.workers w ON w.id = a.worker_id
			WHERE j.id = $1::text::uuid AND w.id = $2::text::uuid
				AND j.status = 'succeeded' AND j.attempts = 1
				AND j.payload = '{"input":42}'::jsonb AND j.result = '{"output":43}'::jsonb
				AND a.attempt_number = 1 AND a.outcome = 'succeeded'
				AND w.queues = ARRAY['default'] AND w.concurrency = 1
		), to_regnamespace('taskforge') IS NOT NULL
	`, jobID, workerID).Scan(&dataPreserved, &legacySchemaExists)
	if err != nil {
		t.Fatal(err)
	}
	if !dataPreserved || legacySchemaExists {
		t.Fatalf("version 5 data preserved = %t, legacy schema exists = %t", dataPreserved, legacySchemaExists)
	}
}

func migrationProvider(t *testing.T, db *sql.DB) *goose.Provider {
	t.Helper()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("."),
		goose.WithTableName("public.goose_db_version"),
		goose.WithDisableGlobalRegistry(true),
	)
	if err != nil {
		t.Fatal(err)
	}
	return provider
}
