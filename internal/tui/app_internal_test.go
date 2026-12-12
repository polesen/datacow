package tui

import (
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/config"
)

func TestCredentialFor(t *testing.T) {
	app := &App{cfg: Config{Datasources: []config.DatasourceConfig{{
		Name:             "prod",
		PasswordEnv:      "PROD_DB_PASSWORD",
		PasswordFile:     "/tmp/pw",
		PasswordKeyring:  "datacow/prod",
		CredentialHelper: []string{"cat", "/tmp/h"},
	}}}}

	got := app.credentialFor("prod")
	if got.Env != "PROD_DB_PASSWORD" || got.File != "/tmp/pw" || got.Keyring != "datacow/prod" || len(got.Helper) != 2 {
		t.Fatalf("credentialFor returned %+v", got)
	}

	missing := app.credentialFor("nope")
	if missing.Env != "" || missing.File != "" || missing.Keyring != "" || missing.Helper != nil {
		t.Fatalf("credentialFor for an unknown name returned %+v", missing)
	}
}

func TestParseConnLabel_NoCredentials(t *testing.T) {
	const secret = "sup3rsecret"

	cases := []struct {
		name string
		dsn  string
		want string
	}{
		{"postgres url", "postgres://datacow:" + secret + "@127.0.0.1:5432/app", "127.0.0.1:5432/app"},
		{"native mysql", "datacow:" + secret + "@tcp(127.0.0.1:3306)/app", "datacow:xxxxx@tcp(127.0.0.1:3306)/app"},
		{"sqlite path", "/Users/me/app.db", "/Users/me/app.db"},
		{"garbage", "bogus " + secret + " string", "[connection string hidden]"},
		{"empty", "", "no connection"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := parseConnLabel(c.dsn)
			if strings.Contains(got, secret) {
				t.Fatalf("label still contains the secret: %q", got)
			}
			if got != c.want {
				t.Fatalf("parseConnLabel(%q) = %q, want %q", c.dsn, got, c.want)
			}
		})
	}
}
