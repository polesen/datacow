package db_test

import (
	"context"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/polesen/datacow/internal/core/db"
)

const tlsFixtureDir = "../../../scripts/testdata/tls"

func skipUnlessReachable(t *testing.T, dsn string) {
	t.Helper()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Skipf("parse TLS DSN: %v", err)
	}
	conn, err := net.DialTimeout("tcp", u.Host, 500*time.Millisecond)
	if err != nil {
		t.Skipf("TLS fixture not reachable at %s: %v", u.Host, err)
	}
	_ = conn.Close()
}

func TestAC_TLS_PostgresVerifyFull(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_TLS_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_TLS_DSN not set")
	}
	skipUnlessReachable(t, dsn)

	assertConnects(t, dsn, db.ConnectOptions{TLS: &db.TLSConfig{
		Mode:     db.TLSVerifyFull,
		RootCert: filepath.Join(tlsFixtureDir, "ca.crt"),
	}})
}

func connectAndPingErr(dsn string, opts db.ConnectOptions) error {
	client, err := db.ConnectWith(dsn, opts)
	if err != nil {
		return err
	}
	defer func() { _ = client.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return client.Ping(ctx)
}

func TestAC_TLS_PostgresVerifyFullRejectsWrongCA(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_TLS_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_TLS_DSN not set")
	}
	skipUnlessReachable(t, dsn)

	err := connectAndPingErr(dsn, db.ConnectOptions{TLS: &db.TLSConfig{
		Mode:     db.TLSVerifyFull,
		RootCert: filepath.Join(tlsFixtureDir, "wrong-ca.crt"),
	}})
	if err == nil {
		t.Fatal("expected certificate verification to fail")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "certificate") {
		t.Fatalf("error does not name certificate verification: %v", err)
	}
}

func TestAC_TLS_PostgresVerifyFullRejectsHostname(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_TLS_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_TLS_DSN not set")
	}
	skipUnlessReachable(t, dsn)

	err := connectAndPingErr(dsn, db.ConnectOptions{TLS: &db.TLSConfig{
		Mode:       db.TLSVerifyFull,
		RootCert:   filepath.Join(tlsFixtureDir, "ca.crt"),
		ServerName: "wrong.example",
	}})
	if err == nil {
		t.Fatal("expected hostname verification to fail")
	}
}

func TestAC_TLS_PostgresRequireAcceptsUntrustedCert(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_TLS_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_TLS_DSN not set")
	}
	skipUnlessReachable(t, dsn)

	assertConnects(t, dsn, db.ConnectOptions{TLS: &db.TLSConfig{Mode: db.TLSRequire}})
}

// MySQL has no TLS fixture, but the mapping must still reach the driver: with
// verify-full and an unrelated CA, the connection has to fail rather than
// silently fall back to plaintext.
func TestAC_TLS_MySQLVerifyFullDoesNotFallBack(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN not set")
	}
	err := connectAndPingErr(dsn, db.ConnectOptions{TLS: &db.TLSConfig{
		Mode:     db.TLSVerifyFull,
		RootCert: filepath.Join(tlsFixtureDir, "ca.crt"),
	}})
	if err == nil {
		t.Fatal("expected TLS verification to fail against the plaintext fixture")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "certificate") && !strings.Contains(strings.ToLower(err.Error()), "tls") {
		t.Fatalf("error does not mention certificate or tls: %v", err)
	}
}

func TestAC_TLS_MySQLDisableConnects(t *testing.T) {
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN not set")
	}
	assertConnects(t, dsn, db.ConnectOptions{TLS: &db.TLSConfig{Mode: db.TLSDisable}})
}
