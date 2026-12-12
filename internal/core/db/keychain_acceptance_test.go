package db_test

import (
	"os"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/polesen/datacow/internal/core/db"
)

func TestAC_CredentialSource_Keychain(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}
	_, pass, _, _, _ := pgParts(t, dsn)

	const service = "datacow-test"
	const account = "credential-source"
	if err := keyring.Set(service, account, pass); err != nil {
		t.Skipf("keychain unavailable, skipping: %v", err)
	}
	t.Cleanup(func() { _ = keyring.Delete(service, account) })

	assertConnects(t, pgWithoutPassword(t, dsn), db.ConnectOptions{
		Credential: db.CredentialSource{Keyring: service + "/" + account},
	})
}
