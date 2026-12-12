package db

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
)

// Connect auto-detects the driver from the DSN and returns a read-only Client.
// Supported forms: postgres://, postgresql://, mysql://, native MySQL DSNs
// (user:pass@tcp(host:port)/db), sqlite: and sqlite:// paths, native file: URIs,
// and bare paths ending in .db, .sqlite or .sqlite3.
func Connect(dsn string) (Client, error) {
	return connectWith(dsn, ConnectOptions{}, true)
}

// ConnectWith connects like Connect, resolving a password from opts when the DSN
// does not already carry one.
func ConnectWith(dsn string, opts ConnectOptions) (Client, error) {
	return connectWith(dsn, opts, true)
}

// ConnectWritable connects like Connect without the read-only guard. Tests use
// it to create and drop their own fixtures.
func ConnectWritable(dsn string) (Client, error) {
	return connectWith(dsn, ConnectOptions{}, false)
}

func connectWith(dsn string, opts ConnectOptions, readOnly bool) (Client, error) {
	if opts.Password != nil {
		return connect(dsn, credential{password: opts.Password}, readOnly)
	}
	cred, err := resolveCredential(dsn, opts.Credential)
	if err != nil {
		return nil, err
	}
	return connect(dsn, cred, readOnly)
}

func connect(dsn string, cred credential, readOnly bool) (Client, error) {
	switch {
	case strings.HasPrefix(dsn, "postgres://"), strings.HasPrefix(dsn, "postgresql://"):
		return newPostgresClient(dsn, cred, readOnly)
	case strings.HasPrefix(dsn, "mysql://"):
		native, err := mysqlURLToNative(dsn)
		if err != nil {
			return nil, fmt.Errorf("parse mysql DSN: %w", redactURLError(err))
		}
		return newMySQLClient(native, cred, readOnly)
	case strings.Contains(dsn, "@tcp("):
		return newMySQLClient(dsn, cred, readOnly)
	case dsn == ":memory:", strings.HasPrefix(dsn, "sqlite:"), strings.HasPrefix(dsn, "file:"), isSQLitePath(dsn):
		return newSQLiteClient(dsn, readOnly)
	default:
		return nil, fmt.Errorf("unsupported DSN %q: prefix must be postgres://, mysql://, sqlite://, file:, or a path ending in .db, .sqlite or .sqlite3", RedactDSN(dsn))
	}
}

func isSQLitePath(dsn string) bool {
	switch strings.ToLower(filepath.Ext(dsn)) {
	case ".db", ".sqlite", ".sqlite3":
		return true
	}
	return false
}

// mysqlURLToNative converts a mysql:// URL to the go-sql-driver/mysql native format.
func mysqlURLToNative(dsn string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", err
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		port = "3306"
	}
	user := u.User.Username()
	pass, _ := u.User.Password()
	db := strings.TrimPrefix(u.Path, "/")
	params := u.RawQuery
	native := fmt.Sprintf("%s:%s@tcp(%s:%s)/%s", user, pass, host, port, db)
	if params != "" {
		native += "?" + params
	}
	return native, nil
}
