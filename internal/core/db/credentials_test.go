package db_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/db"
)

// These tests exercise the paths that fail before a connection is attempted, so
// they need no database.

func TestConnectWith_PasswordEnvNotSet(t *testing.T) {
	_, err := db.ConnectWith("postgres://datacow@127.0.0.1:1/app", db.ConnectOptions{
		Credential: db.CredentialSource{Env: "DATACOW_TEST_UNSET_PASSWORD"},
	})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "password_env DATACOW_TEST_UNSET_PASSWORD is empty or not set") {
		t.Fatalf("error does not name the variable: %v", err)
	}
}

// An empty variable yields nothing, so it is the same hard error as an unset one.
func TestConnectWith_PasswordEnvEmpty(t *testing.T) {
	t.Setenv("DATACOW_TEST_EMPTY_PASSWORD", "")
	_, err := db.ConnectWith("postgres://datacow@127.0.0.1:1/app", db.ConnectOptions{
		Credential: db.CredentialSource{Env: "DATACOW_TEST_EMPTY_PASSWORD"},
	})
	if err == nil || !strings.Contains(err.Error(), "empty or not set") {
		t.Fatalf("expected an empty-variable error, got %v", err)
	}
}

func TestConnectWith_PasswordFileLooseMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pw")
	if err := os.WriteFile(path, []byte("secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := db.ConnectWith("postgres://datacow@127.0.0.1:1/app", db.ConnectOptions{
		Credential: db.CredentialSource{File: path},
	})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "want 0600 or tighter") {
		t.Fatalf("error does not name the mode problem: %v", err)
	}
}

func TestConnectWith_PasswordFileMissing(t *testing.T) {
	_, err := db.ConnectWith("postgres://datacow@127.0.0.1:1/app", db.ConnectOptions{
		Credential: db.CredentialSource{File: filepath.Join(t.TempDir(), "nope")},
	})
	if err == nil || !strings.Contains(err.Error(), "password_file") {
		t.Fatalf("expected a password_file error, got %v", err)
	}
}

func TestConnectWith_PasswordFileEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pw")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := db.ConnectWith("postgres://datacow@127.0.0.1:1/app", db.ConnectOptions{
		Credential: db.CredentialSource{File: path},
	})
	if err == nil || !strings.Contains(err.Error(), "is empty") {
		t.Fatalf("expected an empty-file error, got %v", err)
	}
}

func TestConnectWith_TraceNamesSourceNotSecret(t *testing.T) {
	var lines []string
	client, err := db.ConnectWith("postgres://datacow:sup3rsecret@127.0.0.1:1/app", db.ConnectOptions{
		Trace: func(line string) { lines = append(lines, line) },
	})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	_ = client.Close()

	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "credential: connection_string") {
		t.Fatalf("trace does not name the source:\n%s", joined)
	}
	if !strings.Contains(joined, "tls: driver default") {
		t.Fatalf("trace does not report TLS:\n%s", joined)
	}
	if strings.Contains(joined, "sup3rsecret") {
		t.Fatalf("trace contains the secret:\n%s", joined)
	}
}

func TestConnectWith_KeyringMissingItem(t *testing.T) {
	_, err := db.ConnectWith("postgres://datacow@127.0.0.1:1/app", db.ConnectOptions{
		Credential: db.CredentialSource{Keyring: "datacow-test/missing"},
	})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "password_keyring datacow-test/missing") {
		t.Fatalf("error does not name the key: %v", err)
	}
	// A keychain problem must never read like a bad password.
	if strings.Contains(err.Error(), "password authentication failed") {
		t.Fatalf("error looks like an auth failure: %v", err)
	}
}

func TestConnectWith_HelperFailure(t *testing.T) {
	_, err := db.ConnectWith("postgres://datacow@127.0.0.1:1/app", db.ConnectOptions{
		Credential: db.CredentialSource{Helper: []string{"/bin/sh", "-c", "echo boom >&2; exit 3"}},
	})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "credential_helper") || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("error does not name the helper or its stderr: %v", err)
	}
}
