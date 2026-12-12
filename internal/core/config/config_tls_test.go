package config_test

import (
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/config"
)

func loadWithTLS(t *testing.T, dsn, block string) (*config.Config, error) {
	t.Helper()
	path := writeFile(t, t.TempDir(), "datacow.yaml", `
datasources:
  - name: prod
    connection_string: `+dsn+`
`+block+"\n")
	return config.Load(path)
}

func TestLoad_ValidTLS(t *testing.T) {
	cfg, err := loadWithTLS(t, "postgres://datacow@db/app", `    tls:
      mode: verify-full
      root_cert: /tmp/ca.pem
      server_name: db.internal`)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Datasources[0].TLS == nil || cfg.Datasources[0].TLS.Mode != "verify-full" {
		t.Fatalf("tls not parsed: %+v", cfg.Datasources[0].TLS)
	}
}

func TestLoad_TLSPostgresDatabaseNamedLikeSQLite(t *testing.T) {
	// A database name ending in .db is not a SQLite path.
	_, err := loadWithTLS(t, "postgres://u@h/analytics.db", "    tls:\n      mode: require")
	if err != nil {
		t.Fatalf("valid Postgres DSN rejected: %v", err)
	}
}

func TestLoad_InvalidTLS(t *testing.T) {
	cases := []struct {
		name  string
		dsn   string
		block string
		want  string
	}{
		{"unknown mode", "postgres://u@h/db", "    tls:\n      mode: opportunistic", "tls.mode"},
		{"missing mode", "postgres://u@h/db", "    tls:\n      root_cert: /tmp/ca.pem", "tls.mode"},
		{"root cert without verify-full", "postgres://u@h/db", "    tls:\n      mode: require\n      root_cert: /tmp/ca.pem", "root_cert"},
		{"client cert without key", "postgres://u@h/db", "    tls:\n      mode: verify-full\n      client_cert: /tmp/c.pem", "client_cert"},
		{"sqlite", "sqlite:///tmp/app.db", "    tls:\n      mode: require", "sqlite"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := loadWithTLS(t, c.dsn, c.block)
			if err == nil {
				t.Fatal("expected a validation error")
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error %q does not mention %q", err, c.want)
			}
		})
	}
}
