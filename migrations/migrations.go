// Package migrations applies TaskForge's embedded PostgreSQL schema migrations.
package migrations

import (
	"context"
	"database/sql"
	"embed"
	"fmt"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed *.sql
var files embed.FS

// SchemaVersion is the migration version required by running services.
const SchemaVersion int64 = 5

// Apply runs pending migrations in version order and returns the number applied.
// Each migration is transactional, and a PostgreSQL advisory lock serializes runners.
func Apply(ctx context.Context, db *sql.DB) (int, error) {
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return 0, fmt.Errorf("configure PostgreSQL migration lock: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, files,
		goose.WithSessionLocker(locker),
		goose.WithDisableGlobalRegistry(true),
		// The default search path can change when a schema named after the user is created.
		goose.WithTableName("public.goose_db_version"),
	)
	if err != nil {
		return 0, fmt.Errorf("configure embedded migrations: %w", err)
	}

	applied, err := provider.Up(ctx)
	if err != nil {
		return len(applied), fmt.Errorf("apply pending migrations: %w", err)
	}
	return len(applied), nil
}
