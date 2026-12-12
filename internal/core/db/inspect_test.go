package db_test

import (
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/db"
)

func TestInspect_Postgres(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	password, _ := u.User.Password()
	u.User = url.User(u.User.Username())
	t.Setenv("DATACOW_INSPECT_PW", password)

	insp := db.Inspect(u.String(), db.ConnectOptions{
		Credential: db.CredentialSource{Env: "DATACOW_INSPECT_PW"},
	})
	if insp.Err != nil {
		t.Fatalf("inspect: %v", insp.Err)
	}
	if insp.Driver != "postgres" || insp.Host != "127.0.0.1" || insp.Port != "5432" {
		t.Fatalf("unexpected inspection: %+v", insp)
	}
	if insp.Database == "" || insp.User == "" {
		t.Fatalf("database or user missing: %+v", insp)
	}
	if insp.PasswordSource != "password_env DATACOW_INSPECT_PW" {
		t.Fatalf("password source = %q", insp.PasswordSource)
	}
}

func TestInspect_MySQL(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN not set")
	}
	i := strings.LastIndex(dsn, "@tcp(")
	if i < 0 {
		t.Fatalf("unexpected TEST_MYSQL_DSN: %q", dsn)
	}
	user := strings.SplitN(dsn[:i], ":", 2)[0]
	t.Setenv("DATACOW_INSPECT_PW", "whatever")

	insp := db.Inspect(user+"@"+dsn[i+1:], db.ConnectOptions{
		Credential: db.CredentialSource{Env: "DATACOW_INSPECT_PW"},
	})
	if insp.Err != nil {
		t.Fatalf("inspect: %v", insp.Err)
	}
	if insp.Driver != "mysql" || insp.Host != "127.0.0.1" || insp.Port != "3306" {
		t.Fatalf("unexpected inspection: %+v", insp)
	}
	if insp.PasswordSource != "password_env DATACOW_INSPECT_PW" {
		t.Fatalf("password source = %q", insp.PasswordSource)
	}
}

func TestInspect_SQLiteAndTLS(t *testing.T) {
	insp := db.Inspect("sqlite:///tmp/app.db", db.ConnectOptions{
		TLS: &db.TLSConfig{Mode: db.TLSRequire},
	})
	if insp.Driver != "sqlite" || insp.PasswordSource != "none" || insp.TLSMode != "require" {
		t.Fatalf("unexpected inspection: %+v", insp)
	}
}

func TestInspect_ConfiguredSourceError(t *testing.T) {
	insp := db.Inspect("postgres://datacow@127.0.0.1:5432/app", db.ConnectOptions{
		Credential: db.CredentialSource{Env: "DATACOW_INSPECT_MISSING"},
	})
	if insp.Err == nil {
		t.Fatal("expected an error for the missing variable")
	}
	if insp.PasswordSource != "password_env DATACOW_INSPECT_MISSING" {
		t.Fatalf("password source = %q", insp.PasswordSource)
	}
	if insp.Driver != "postgres" {
		t.Fatalf("driver = %q, want postgres despite the credential error", insp.Driver)
	}
}

func TestInspect_MalformedMySQLRedactsPassword(t *testing.T) {
	const secret = "sup3rsecret"

	t.Run("url form", func(t *testing.T) {
		insp := db.Inspect("mysql://datacow:"+secret+"@127.0.0.1:bad/app", db.ConnectOptions{})
		if insp.Err == nil {
			t.Fatal("expected a parse error")
		}
		assertRedacted(t, insp.Err.Error(), secret)
	})

	t.Run("postgres url form", func(t *testing.T) {
		insp := db.Inspect("postgres://datacow:"+secret+"@127.0.0.1:bad/app", db.ConnectOptions{})
		if insp.Err == nil {
			t.Fatal("expected a parse error")
		}
		assertRedacted(t, insp.Err.Error(), secret)
	})
}

// assertRedacted fails when message carries secret or lacks the redaction mark.
func assertRedacted(t *testing.T, message, secret string) {
	t.Helper()
	if strings.Contains(message, secret) {
		t.Fatalf("error leaks the password: %s", message)
	}
	if !strings.Contains(message, "xxxxx") {
		t.Fatalf("error does not show the redacted form: %s", message)
	}
}

func TestInspect_Unsupported(t *testing.T) {
	insp := db.Inspect("bogus sup3rsecret string", db.ConnectOptions{})
	if insp.Err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(insp.Err.Error(), "sup3rsecret") {
		t.Fatalf("error leaks the input: %v", insp.Err)
	}
}
