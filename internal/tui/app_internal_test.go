package tui

import (
	"strings"
	"testing"
)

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
