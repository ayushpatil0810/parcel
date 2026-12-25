//go:build integration

package postgres

import (
	"testing"
	"time"

	"taskforge/internal/testpostgres"
	"taskforge/migrations"
)

func TestCheckSchemaRequiresCompatibleMigrationVersion(t *testing.T) {
	pool := testpostgres.New(t)
	store := New(pool, 5*time.Second)
	if err := store.CheckSchema(t.Context(), migrations.SchemaVersion); err != nil {
		t.Fatal(err)
	}
	if err := store.CheckSchema(t.Context(), migrations.SchemaVersion+1); err == nil {
		t.Fatal("readiness accepted an incompatible migration version")
	}
	pool.Close()
	if err := store.CheckSchema(t.Context(), migrations.SchemaVersion); err == nil {
		t.Fatal("readiness accepted an unavailable PostgreSQL pool")
	}
}
