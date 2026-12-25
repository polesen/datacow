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

// connectWith resolves credentials and TLS. A password supplied by the caller
// (an interactive prompt) overrides the password field but keeps everything else
// resolution found, such as the user from ~/.my.cnf.
func connectWith(dsn string, opts ConnectOptions, readOnly bool) (Client, error) {
	cred, err := resolveCredential(dsn, opts.Credential)
	if err != nil {
		if opts.Trace != nil {
			opts.Trace("credential: error: " + err.Error())
		}
		if opts.Password == nil {
			return nil, err
		}
		// The prompt only runs when no configured source exists, so a partial
		// resolution is still useful for the retry.
		cred = credential{}
	}
	if opts.Password != nil {
		cred.password = opts.Password
		cred.source = "prompt"
	}
	if opts.Trace != nil {
		opts.Trace("credential: " + cred.source)
		opts.Trace("tls: " + tlsModeLabel(opts.TLS))
	}
	return connect(dsn, connectParams{cred: cred, tls: opts.TLS, readOnly: readOnly})
}

func tlsModeLabel(t *TLSConfig) string {
	if t == nil {
		return "driver default"
	}
	return string(t.Mode)
}

func connect(dsn string, params connectParams) (Client, error) {
	switch {
	case strings.HasPrefix(dsn, "postgres://"), strings.HasPrefix(dsn, "postgresql://"):
		return newPostgresClient(dsn, params)
	case strings.HasPrefix(dsn, "mysql://"):
		native, err := mysqlURLToNative(dsn)
		if err != nil {
			return nil, fmt.Errorf("parse mysql DSN: %w", redactURLError(err))
		}
		return newMySQLClient(native, params)
	case strings.Contains(dsn, "@tcp("):
		return newMySQLClient(dsn, params)
	case dsn == ":memory:", strings.HasPrefix(dsn, "sqlite:"), strings.HasPrefix(dsn, "file:"), isSQLitePath(dsn):
		return newSQLiteClient(dsn, params.readOnly)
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
	// A decoded ? or / would become DSN structure in the native form below
	// (a parameter separator, or part of a second path segment), letting a
	// database name smuggle driver parameters such as tls=skip-verify.
	if strings.ContainsAny(db, "?/#") {
		return "", fmt.Errorf("mysql database name %q must not contain '?', '/', or '#'", db)
	}
	params := u.RawQuery
	native := fmt.Sprintf("%s:%s@tcp(%s:%s)/%s", user, pass, host, port, db)
	if params != "" {
		native += "?" + params
	}
	return native, nil
}
