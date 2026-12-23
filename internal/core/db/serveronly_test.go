package db_test

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
)

// mysqlDBNameAndRest splits a TEST_MYSQL_DSN into its database name and any
// "?params" suffix, for both the native and mysql:// URL forms.
func mysqlDBNameAndRest(t *testing.T, dsn string) (string, string) {
	t.Helper()
	if strings.HasPrefix(dsn, "mysql://") {
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatalf("parse TEST_MYSQL_DSN: %v", err)
		}
		rest := ""
		if u.RawQuery != "" {
			rest = "?" + u.RawQuery
		}
		return strings.TrimPrefix(u.Path, "/"), rest
	}
	i := strings.Index(dsn, "@tcp(")
	if i < 0 {
		t.Fatalf("unrecognized TEST_MYSQL_DSN form")
	}
	rest := dsn[i+len("@tcp("):]
	j := strings.Index(rest, ")")
	if j < 0 {
		t.Fatalf("unrecognized TEST_MYSQL_DSN form")
	}
	tail := rest[j+1:]
	tail = strings.TrimPrefix(tail, "/")
	name, params, _ := strings.Cut(tail, "?")
	if params != "" {
		params = "?" + params
	}
	return name, params
}

// mysqlServerOnlyDSN derives a no-database DSN from TEST_MYSQL_DSN.
func mysqlServerOnlyDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN not set")
	}
	if strings.HasPrefix(dsn, "mysql://") {
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatalf("parse TEST_MYSQL_DSN: %v", err)
		}
		u.Path = "/"
		return u.String()
	}
	i := strings.Index(dsn, "@tcp(")
	if i < 0 {
		t.Fatalf("unrecognized TEST_MYSQL_DSN form")
	}
	rest := dsn[i+len("@tcp("):]
	j := strings.Index(rest, ")")
	if j < 0 {
		t.Fatalf("unrecognized TEST_MYSQL_DSN form")
	}
	_, params := mysqlDBNameAndRest(t, dsn)
	return dsn[:i+len("@tcp(")+j+1] + "/" + params
}

// mysqlServerOnlyNativeDSNNoSlash derives the native form with no slash at
// all, which ParseDSN rejects without normalization.
func mysqlServerOnlyNativeDSNNoSlash(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("TEST_MYSQL_DSN not set")
	}
	if strings.HasPrefix(dsn, "mysql://") {
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatalf("parse TEST_MYSQL_DSN: %v", err)
		}
		port := u.Port()
		if port == "" {
			port = "3306"
		}
		pass, _ := u.User.Password()
		return fmt.Sprintf("%s:%s@tcp(%s:%s)", u.User.Username(), pass, u.Hostname(), port)
	}
	i := strings.Index(dsn, "@tcp(")
	if i < 0 {
		t.Fatalf("unrecognized TEST_MYSQL_DSN form")
	}
	rest := dsn[i+len("@tcp("):]
	j := strings.Index(rest, ")")
	if j < 0 {
		t.Fatalf("unrecognized TEST_MYSQL_DSN form")
	}
	_, params := mysqlDBNameAndRest(t, dsn)
	return dsn[:i+len("@tcp(")+j+1] + params
}

// postgresServerOnlyDSN derives a no-database DSN from TEST_POSTGRES_DSN.
func postgresServerOnlyDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse TEST_POSTGRES_DSN: %v", err)
	}
	u.Path = ""
	return u.String()
}
