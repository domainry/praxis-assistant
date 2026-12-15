package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfiguredDatabase(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want bool
	}{
		{name: "missing development config"},
		{name: "development SQLite", env: map[string]string{"APP_ENV": "development", "APP_DB_PATH": "data/runtime.db", "DATABASE_DRIVER": "sqlite"}},
		{name: "development file database", env: map[string]string{"DATABASE_DRIVER": "sqlite"}},
		{name: "development missing connection", env: map[string]string{"DATABASE_DRIVER": "postgres"}},
		{name: "development missing verification", env: map[string]string{"DATABASE_DRIVER": "postgres", "DATABASE_DSN_FILE": "connection-file"}},
		{name: "development old path", env: map[string]string{"DATABASE_DRIVER": "postgres", "DATABASE_DSN_FILE": "connection-file", "APP_DB_PATH": "runtime.db"}},
		{name: "development MySQL", env: map[string]string{"DATABASE_DRIVER": "mysql", "DATABASE_DSN": "connection"}},
		{name: "production URL", env: map[string]string{"APP_ENV": "production", "DATABASE_URL_FILE": "connection-file"}, want: true},
		{name: "production DSN", env: map[string]string{"APP_ENV": "production", "DATABASE_DRIVER": "mysql", "DATABASE_DSN": "connection"}, want: true},
		{name: "production missing connection", env: map[string]string{"APP_ENV": "production"}},
		{name: "production PostgreSQL file", env: map[string]string{"APP_ENV": "production", "DATABASE_DRIVER": "postgres", "DATABASE_DSN_FILE": "connection-file"}, want: true},
		{name: "production PostgreSQL DSN", env: map[string]string{"APP_ENV": "production", "DATABASE_DRIVER": "postgres", "DATABASE_DSN": "connection"}, want: true},
		{name: "production PostgreSQL URL", env: map[string]string{"APP_ENV": "production", "DATABASE_DRIVER": "postgres", "DATABASE_URL": "connection"}},
		{name: "production URL and DSN", env: map[string]string{"APP_ENV": "production", "DATABASE_DRIVER": "mysql", "DATABASE_DSN_FILE": "connection-file", "DATABASE_URL": "connection"}},
		{name: "production conflicting DSNs", env: map[string]string{"APP_ENV": "production", "DATABASE_DRIVER": "postgres", "DATABASE_DSN_FILE": "connection-file", "DATABASE_DSN": "connection"}},
		{name: "production file database", env: map[string]string{"APP_ENV": "production", "DATABASE_DRIVER": "sqlite", "DATABASE_DSN_FILE": "connection-file"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := configuredDatabase(func(name string) string { return test.env[name] }); got != test.want {
				t.Fatalf("configuredDatabase() = %t, want %t", got, test.want)
			}
		})
	}
}

func TestDevelopmentDatabase(t *testing.T) {
	const target = "postgres://127.0.0.1:5432/praxis_recorder?sslmode=disable"
	for _, tc := range []struct {
		name, dsn string
		overrides map[string]string
		want      bool
	}{
		{"current local database", target, nil, true},
		{"keyword DSN", "host=localhost dbname=praxis_recorder", nil, true},
		{"empty file", "  ", nil, false},
		{"invalid file", "?", nil, false},
		{"different database", "postgres://127.0.0.1/another", nil, false},
		{"different host", "postgres://other.invalid/praxis_recorder", nil, false},
		{"remote fallback", "host=127.0.0.1,other.invalid dbname=praxis_recorder", nil, false},
		{"different schema", target + "&search_path=other", nil, false},
		{"apply mode", target, map[string]string{"DATABASE_MIGRATION_MODE": "apply"}, false},
		{"alternate file", target, map[string]string{"APP_DB_PATH": "runtime.db"}, false},
		{"inline DSN", target, map[string]string{"DATABASE_DSN": target}, false},
		{"override URL", target, map[string]string{"DATABASE_URL": target}, false},
		{"migration override", target, map[string]string{"DATABASE_MIGRATION_DSN": target}, false},
		{"public schema", target, map[string]string{"DATABASE_SCHEMA": "public"}, false},
		{"schema override", target, map[string]string{"DATABASE_SCHEMA": "other"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), ".runtime-dsn")
			if err := os.WriteFile(path, []byte(tc.dsn+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			env := map[string]string{"APP_ENV": "development", "DATABASE_DRIVER": "postgres", "DATABASE_DSN_FILE": path, "DATABASE_SCHEMA": localSchema, "DATABASE_MIGRATION_MODE": "verify"}
			for k, v := range tc.overrides {
				env[k] = v
			}
			if got := configuredDatabase(func(key string) string { return env[key] }); got != tc.want {
				t.Fatalf("configuredDatabase() = %t, want %t", got, tc.want)
			}
		})
	}
}
