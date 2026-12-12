package db_test

import (
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/db"
)

func TestRedactDSN(t *testing.T) {
	const secret = "sup3rsecret"

	cases := []struct {
		name string
		in   string
		want string // exact output, or "" when only the absence of secret is asserted
	}{
		{"postgres url", "postgres://datacow:" + secret + "@127.0.0.1:5432/app", "postgres://datacow:xxxxx@127.0.0.1:5432/app"},
		{"postgres url escaped pass", "postgres://datacow:p%40ss:" + secret + "@h/app", ""},
		{"postgres url user only", "postgres://datacow@127.0.0.1:5432/app", "postgres://datacow@127.0.0.1:5432/app"},
		{"mysql url", "mysql://datacow:" + secret + "@127.0.0.1:3306/app", "mysql://datacow:xxxxx@127.0.0.1:3306/app"},
		{"native mysql", "datacow:" + secret + "@tcp(127.0.0.1:3306)/app", "datacow:xxxxx@tcp(127.0.0.1:3306)/app"},
		{"native mysql no password", "datacow@tcp(127.0.0.1:3306)/app", "datacow@tcp(127.0.0.1:3306)/app"},
		{"pgx keyword quoted", "host=h user=u password='" + secret + "' dbname=app", "host=h user=u password=xxxxx dbname=app"},
		{"pgx keyword bare", "host=h password=" + secret + " dbname=app", "host=h password=xxxxx dbname=app"},
		{"pgx keyword sslpassword", "host=h sslpassword=" + secret, "host=h sslpassword=xxxxx"},
		{"query param password", "postgres://datacow@h/app?password=" + secret + "&sslmode=require", ""},
		{"sqlite path", "/Users/me/app.db", "/Users/me/app.db"},
		{"file uri", "file:app.db?mode=ro", "file:app.db?mode=ro"},
		{"memory", ":memory:", ":memory:"},
		{"empty", "", ""},
		{"garbage", "bogus " + secret + " string", "[connection string hidden]"},
		{"native mysql unix socket", "u:" + secret + "@unix(/tmp/mysql.sock)/app.db", "u:xxxxx@unix(/tmp/mysql.sock)/app.db"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := db.RedactDSN(c.in)
			if strings.Contains(got, secret) {
				t.Fatalf("redacted output still contains the secret: %q", got)
			}
			if c.want != "" && got != c.want {
				t.Fatalf("RedactDSN(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

// The property that matters more than any exact rendering: no accepted DSN form
// leaks its password, whatever the password contains.
func TestRedactDSN_NoLeakForAnyForm(t *testing.T) {
	passwords := []string{"plain", "p@ss:word", "p#ss?w=rd&x", "space pass", `back\slash`, "pässwörd", "quote'd"}

	build := func(pw string) []string {
		return []string{
			"postgres://user:" + pw + "@h:5432/db",
			"mysql://user:" + pw + "@h:3306/db",
			"user:" + pw + "@tcp(h:3306)/db",
			"host=h user=user password='" + pw + "' dbname=db",
		}
	}
	for _, pw := range passwords {
		for _, dsn := range build(pw) {
			if strings.Contains(db.RedactDSN(dsn), pw) {
				t.Fatalf("password %q leaked from %q", pw, dsn)
			}
		}
	}
}
