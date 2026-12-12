package db

import (
	"testing"
)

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
