package db_test

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/polesen/datacow/internal/core/db"
)

func assertConnects(t *testing.T, dsn string, opts db.ConnectOptions) {
	t.Helper()
	client, err := db.ConnectWith(dsn, opts)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = client.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
}

func writePasswordFile(t *testing.T, password string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(path, []byte(password+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func pgParts(t *testing.T, dsn string) (user, pass, host, port, dbname string) {
	t.Helper()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse TEST_POSTGRES_DSN: %v", err)
	}
	pass, _ = u.User.Password()
	port = u.Port()
	if port == "" {
		port = "5432"
	}
	return u.User.Username(), pass, u.Hostname(), port, strings.TrimPrefix(u.Path, "/")
}

func pgWithoutPassword(t *testing.T, dsn string) string {
	t.Helper()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse TEST_POSTGRES_DSN: %v", err)
	}
	u.User = url.User(u.User.Username())
	return u.String()
}

// mysqlParts splits a native DSN into its credential and returns the DSN with the
// password removed.
func mysqlParts(t *testing.T, dsn string) (user, pass, withoutPassword string) {
	t.Helper()
	i := strings.LastIndex(dsn, "@tcp(")
	if i < 0 {
		t.Fatalf("TEST_MYSQL_DSN is not a native DSN: %q", dsn)
	}
	userinfo := dsn[:i]
	user, pass, _ = strings.Cut(userinfo, ":")
	return user, pass, user + dsn[i:]
}

func TestAC_CredentialSource_Postgres(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}
	_, pass, _, _, _ := pgParts(t, dsn)
	noPass := pgWithoutPassword(t, dsn)
	t.Setenv("DATACOW_TEST_PG_PW", pass)

	cases := []struct {
		name string
		opts db.ConnectOptions
	}{
		{"env", db.ConnectOptions{Credential: db.CredentialSource{Env: "DATACOW_TEST_PG_PW"}}},
		{"file", db.ConnectOptions{Credential: db.CredentialSource{File: writePasswordFile(t, pass)}}},
		{"helper", db.ConnectOptions{Credential: db.CredentialSource{Helper: []string{"/bin/sh", "-c", "printf %s " + pass}}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assertConnects(t, noPass, c.opts)
		})
	}
}

func TestAC_CredentialSource_MySQL(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN not set")
	}
	_, pass, noPass := mysqlParts(t, dsn)
	t.Setenv("DATACOW_TEST_MYSQL_PW", pass)

	cases := []struct {
		name string
		opts db.ConnectOptions
	}{
		{"env", db.ConnectOptions{Credential: db.CredentialSource{Env: "DATACOW_TEST_MYSQL_PW"}}},
		{"file", db.ConnectOptions{Credential: db.CredentialSource{File: writePasswordFile(t, pass)}}},
		{"helper", db.ConnectOptions{Credential: db.CredentialSource{Helper: []string{"/bin/sh", "-c", "printf %s " + pass}}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assertConnects(t, noPass, c.opts)
		})
	}
}

// A password in the DSN wins over every configured source.
func TestAC_CredentialSource_DSNWins(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}
	t.Setenv("DATACOW_TEST_PG_WRONG", "wrong")
	assertConnects(t, dsn, db.ConnectOptions{
		Credential: db.CredentialSource{Env: "DATACOW_TEST_PG_WRONG"},
	})
}

// The fallback net: Postgres resolves ~/.pgpass through pgx with no datacow code.
func TestAC_Ambient_PostgresPassfile(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}
	user, pass, host, port, dbname := pgParts(t, dsn)
	passfile := filepath.Join(t.TempDir(), "pgpass")
	line := strings.Join([]string{host, port, dbname, user, pass}, ":") + "\n"
	if err := os.WriteFile(passfile, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PGPASSFILE", passfile)
	t.Setenv("PGPASSWORD", "")

	assertConnects(t, pgWithoutPassword(t, dsn), db.ConnectOptions{})
}

// The fallback net: MySQL has no driver support, so datacow reads MYSQL_PWD.
func TestAC_Ambient_MySQLPasswordEnv(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN not set")
	}
	_, pass, noPass := mysqlParts(t, dsn)
	t.Setenv("MYSQL_PWD", pass)

	assertConnects(t, noPass, db.ConnectOptions{})
}

// IsAuthError separates "the server rejected the credential" from every other
// failure, which is what makes a prompt safe to offer.
func TestAC_IsAuthError(t *testing.T) {
	cases := []struct {
		env   string
		dsn   string
		strip func(string) string
	}{
		{"TEST_POSTGRES_DSN", os.Getenv("TEST_POSTGRES_DSN"), func(s string) string {
			u, _ := url.Parse(s)
			u.User = url.UserPassword(u.User.Username(), "wrong-password")
			return u.String()
		}},
		{"TEST_MYSQL_DSN", os.Getenv("TEST_MYSQL_DSN"), func(s string) string {
			i := strings.LastIndex(s, "@tcp(")
			user, _, _ := strings.Cut(s[:i], ":")
			return user + ":wrong-password" + s[i:]
		}},
	}
	for _, c := range cases {
		t.Run(c.env, func(t *testing.T) {
			if c.dsn == "" {
				t.Skipf("%s not set", c.env)
			}
			client, err := db.Connect(c.strip(c.dsn))
			if err != nil {
				t.Fatalf("connect: %v", err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			err = client.Ping(ctx)
			cancel()
			_ = client.Close()
			if !db.IsAuthError(err) {
				t.Fatalf("wrong password did not classify as auth error: %v", err)
			}
		})
	}
}

// The fallback net: MySQL has no driver support, so datacow reads ~/.my.cnf.
func TestAC_Ambient_MySQLCnf(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN not set")
	}
	user, pass, _ := mysqlParts(t, dsn)

	home := t.TempDir()
	cnf := "[client]\nuser=" + user + "\npassword=" + pass + "\n"
	if err := os.WriteFile(filepath.Join(home, ".my.cnf"), []byte(cnf), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("MYSQL_PWD", "")

	// Drop the user too, so the file's user is exercised.
	i := strings.LastIndex(dsn, "@tcp(")
	assertConnects(t, dsn[i:], db.ConnectOptions{})
}
