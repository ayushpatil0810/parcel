package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoadDatabase(t *testing.T) {
	const dsn = "postgres://example.invalid/taskforge"
	for _, tt := range []struct {
		name string
		env  map[string]string
		want Database
	}{
		{"defaults", map[string]string{"DATABASE_URL": dsn}, Database{dsn, 16, 3 * time.Second}},
		{
			name: "overrides",
			env:  map[string]string{"DATABASE_URL": dsn, "DB_MAX_CONNS": "4", "DB_QUERY_TIMEOUT": "250ms"},
			want: Database{dsn, 4, 250 * time.Millisecond},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := LoadDatabase(func(key string) (string, bool) {
				value, ok := tt.env[key]
				return value, ok
			})
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("got pool size %d and timeout %s, want %d and %s", got.MaxConns, got.QueryTimeout, tt.want.MaxConns, tt.want.QueryTimeout)
			}
		})
	}
}

func TestLoadDatabaseRejectsInvalidSettings(t *testing.T) {
	for _, tt := range []struct {
		key, value string
	}{
		{"DATABASE_URL", " "},
		{"DB_MAX_CONNS", ""},
		{"DB_MAX_CONNS", "invalid"},
		{"DB_MAX_CONNS", "0"},
		{"DB_MAX_CONNS", "1025"},
		{"DB_QUERY_TIMEOUT", "invalid"},
		{"DB_QUERY_TIMEOUT", "-1s"},
		{"DB_QUERY_TIMEOUT", "61s"},
	} {
		t.Run(tt.key+"/"+tt.value, func(t *testing.T) {
			cfg, err := LoadDatabase(func(key string) (string, bool) {
				if key == tt.key {
					return tt.value, true
				}
				return "postgres://example.invalid/taskforge", key == "DATABASE_URL"
			})
			if err == nil || !strings.Contains(err.Error(), tt.key) {
				t.Fatalf("expected an error about %s, got %v", tt.key, err)
			}
			if cfg != (Database{}) {
				t.Fatal("expected no configuration on error")
			}
		})
	}
}
