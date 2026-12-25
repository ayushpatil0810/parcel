//go:build integration

package migrations_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"taskforge/internal/testpostgres"
	"taskforge/migrations"
)

func TestSchemaConstraints(t *testing.T) {
	pool := testpostgres.New(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	var id string
	if err := pool.QueryRow(ctx,
		`INSERT INTO taskforge.jobs (type, payload) VALUES ('report', '{}') RETURNING id::text`,
	).Scan(&id); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name string
		sql  string
	}{
		{"payload object", `UPDATE taskforge.jobs SET payload = '[]' WHERE id = $1::text::uuid`},
		{"priority range", `UPDATE taskforge.jobs SET priority = 10 WHERE id = $1::text::uuid`},
		{"retry budget", `UPDATE taskforge.jobs SET attempts = max_attempts WHERE id = $1::text::uuid`},
		{"required lease", `UPDATE taskforge.jobs SET status = 'running' WHERE id = $1::text::uuid`},
		{"partial lease", `UPDATE taskforge.jobs SET lease_token = gen_random_uuid() WHERE id = $1::text::uuid`},
		{"terminal timestamp", `UPDATE taskforge.jobs SET status = 'succeeded' WHERE id = $1::text::uuid`},
		{"idempotency fingerprint", `UPDATE taskforge.jobs SET idempotency_key = 'key' WHERE id = $1::text::uuid`},
		{"attempt timestamp", `INSERT INTO taskforge.job_attempts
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
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("."),
		goose.WithTableName("public.goose_db_version"),
		goose.WithDisableGlobalRegistry(true),
	)
	if err != nil {
		t.Fatal(err)
	}
	rolledBack, err := provider.DownTo(ctx, 0)
	if err != nil || len(rolledBack) < 2 {
		t.Fatalf("rollback applied %d versions, error = %v", len(rolledBack), err)
	}
	var schemaExists bool
	if err := db.QueryRowContext(ctx, `SELECT to_regnamespace('taskforge') IS NOT NULL`).Scan(&schemaExists); err != nil {
		t.Fatal(err)
	}
	if schemaExists {
		t.Fatal("TaskForge schema still exists after rollback")
	}
	reapplied, err := migrations.Apply(ctx, db)
	if err != nil || reapplied != len(rolledBack) {
		t.Fatalf("reapplied %d versions, want %d, error = %v", reapplied, len(rolledBack), err)
	}
}
