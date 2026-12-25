//go:build integration

// Package testpostgres provides isolated PostgreSQL databases for integration tests.
package testpostgres

import (
	"context"
	"crypto/rand"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"taskforge/migrations"
)

// New creates, migrates, and registers cleanup for a dedicated test database.
// TASKFORGE_TEST_DATABASE_URL must point to a test cluster role with CREATEDB.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()

	url := os.Getenv("TASKFORGE_TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("TASKFORGE_TEST_DATABASE_URL is required for integration tests")
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal("TASKFORGE_TEST_DATABASE_URL is not a valid PostgreSQL connection string")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	admin, err := pgx.ConnectConfig(ctx, cfg.ConnConfig)
	if err != nil {
		t.Fatal("connect to integration PostgreSQL: check the test connection settings")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := admin.Close(ctx); err != nil {
			t.Errorf("close integration administration connection: %v", err)
		}
	})

	name := "taskforge_test_" + strings.ToLower(rand.Text())
	identifier := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+identifier); err != nil {
		t.Fatalf("create isolated test database: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.Exec(ctx, "DROP DATABASE "+identifier); err != nil {
			t.Errorf("drop isolated test database %s: %v", name, err)
		}
	})

	cfg.ConnConfig.Database = name
	cfg.MaxConns = 8
	db := stdlib.OpenDB(*cfg.ConnConfig)
	defer db.Close()
	if _, err := migrations.Apply(ctx, db); err != nil {
		t.Fatalf("migrate isolated test database: %v", err)
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("configure isolated PostgreSQL pool")
	}
	t.Cleanup(pool.Close)
	return pool
}
