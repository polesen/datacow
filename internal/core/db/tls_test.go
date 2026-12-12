package db

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestHasDSNPassword(t *testing.T) {
	cases := map[string]bool{
		"postgres://u:p@h/db":          true,
		"postgres://u@h/db":            false,
		"postgres://u@h/db?password=x": true,
		"mysql://u@h/db?password=x":    false, // go-sql-driver treats it as a session variable
		"mysql://u:p@h/db":             true,
		"u:p@tcp(h:3306)/db":           true,
		"u@tcp(h:3306)/db":             false,
		"host=h user=u password=x":     true,
		"host=h user=u sslpassword=x":  true,
		"host=h user=u dbname=app":     false,
	}
	for dsn, want := range cases {
		if got := hasDSNPassword(dsn); got != want {
			t.Errorf("hasDSNPassword(%q) = %v, want %v", dsn, got, want)
		}
	}
}

func TestApplyTLS_MultiHostKeepsFailover(t *testing.T) {
	cfg, err := pgx.ParseConfig("postgres://u:p@h1:5432,h2:5433/db?sslmode=prefer")
	if err != nil {
		t.Fatalf("parse multi-host DSN: %v", err)
	}
	if len(cfg.Fallbacks) == 0 {
		t.Skip("pgx produced no fallbacks for this DSN")
	}

	if err := applyTLS(cfg, &TLSConfig{Mode: TLSRequire}); err != nil {
		t.Fatalf("applyTLS: %v", err)
	}
	if cfg.TLSConfig == nil {
		t.Fatal("primary host lost TLS")
	}
	if len(cfg.Fallbacks) != 1 {
		t.Fatalf("fallbacks = %d, want one for h2", len(cfg.Fallbacks))
	}
	fb := cfg.Fallbacks[0]
	if fb.Host != "h2" || fb.Port != 5433 {
		t.Fatalf("fallback = %s:%d, want h2:5433", fb.Host, fb.Port)
	}
	if fb.TLSConfig == nil {
		t.Fatal("the plaintext downgrade entry survived")
	}
}

func TestApplyTLS_SingleHostDropsDowngrade(t *testing.T) {
	cfg, err := pgx.ParseConfig("postgres://u:p@h1/db?sslmode=prefer")
	if err != nil {
		t.Fatal(err)
	}
	if err := applyTLS(cfg, &TLSConfig{Mode: TLSVerifyFull}); err != nil {
		t.Fatal(err)
	}
	if cfg.TLSConfig == nil {
		t.Fatal("TLS config missing")
	}
	if len(cfg.Fallbacks) != 0 {
		t.Fatalf("fallbacks = %d, want 0", len(cfg.Fallbacks))
	}
}

func TestTLSConfig_Build(t *testing.T) {
	t.Run("disable returns nil", func(t *testing.T) {
		cfg, err := (&TLSConfig{Mode: TLSDisable}).build("db.example")
		if err != nil {
			t.Fatal(err)
		}
		if cfg != nil {
			t.Fatalf("got %+v, want nil", cfg)
		}
	})

	t.Run("require skips verification but keeps SNI", func(t *testing.T) {
		cfg, err := (&TLSConfig{Mode: TLSRequire}).build("db.example")
		if err != nil {
			t.Fatal(err)
		}
		if !cfg.InsecureSkipVerify {
			t.Fatal("require must not verify the certificate")
		}
		if cfg.ServerName != "db.example" {
			t.Fatalf("ServerName = %q", cfg.ServerName)
		}
	})

	t.Run("server_name overrides the host", func(t *testing.T) {
		cfg, err := (&TLSConfig{Mode: TLSRequire, ServerName: "override.example"}).build("db.example")
		if err != nil {
			t.Fatal(err)
		}
		if cfg.ServerName != "override.example" {
			t.Fatalf("ServerName = %q", cfg.ServerName)
		}
	})

	t.Run("unknown mode", func(t *testing.T) {
		if _, err := (&TLSConfig{Mode: "bogus"}).build("h"); err == nil {
			t.Fatal("expected an error")
		}
	})

	t.Run("missing root cert", func(t *testing.T) {
		if _, err := (&TLSConfig{Mode: TLSVerifyFull, RootCert: "/nonexistent/ca.pem"}).build("h"); err == nil {
			t.Fatal("expected an error")
		}
	})

	t.Run("client certificate pair", func(t *testing.T) {
		cfg, err := (&TLSConfig{
			Mode:       TLSVerifyFull,
			RootCert:   "../../../scripts/testdata/tls/ca.crt",
			ClientCert: "../../../scripts/testdata/tls/server.crt",
			ClientKey:  "../../../scripts/testdata/tls/server.key",
		}).build("localhost")
		if err != nil {
			t.Fatal(err)
		}
		if len(cfg.Certificates) != 1 {
			t.Fatalf("certificates = %d", len(cfg.Certificates))
		}
	})
}
