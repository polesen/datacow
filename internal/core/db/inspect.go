package db

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
)

// Inspection describes how a datasource would connect. It never carries a secret
// value, only the name of the source that supplies one.
type Inspection struct {
	Driver         string // postgres, mysql, sqlite, or unknown
	Host           string
	Port           string
	Database       string
	User           string
	PasswordSource string // e.g. "password_env PROD_DB_PASSWORD", "none"
	TLSMode        string // "driver default" when no tls block is configured
	Err            error  // the first problem found while resolving this datasource
}

// Inspect resolves a datasource without opening a connection.
func Inspect(dsn string, opts ConnectOptions) Inspection {
	insp := Inspection{
		Driver:         "unknown",
		PasswordSource: "none",
		TLSMode:        tlsModeLabel(opts.TLS),
	}

	cred, err := resolveCredential(dsn, opts.Credential)
	if cred.source != "" {
		insp.PasswordSource = cred.source
	}
	if err != nil {
		insp.Err = err
	}

	switch {
	case isPostgresDSN(dsn):
		cfg, perr := pgx.ParseConfig(dsn)
		if perr != nil {
			insp.Err = firstError(insp.Err, redactParseError(perr, dsn))
			return insp
		}
		insp.Driver = "postgres"
		insp.Host = cfg.Host
		insp.Port = strconv.Itoa(int(cfg.Port))
		insp.Database = cfg.Database
		if insp.Database == "" {
			insp.Database = "postgres"
		}
		insp.User = cfg.User
		if insp.PasswordSource == "none" && cfg.Password != "" {
			insp.PasswordSource = "PGPASSWORD or ~/.pgpass"
		}

	case isMySQLDSN(dsn):
		native := dsn
		if strings.HasPrefix(dsn, "mysql://") {
			converted, cerr := mysqlURLToNative(dsn)
			if cerr != nil {
				insp.Err = firstError(insp.Err, redactParseError(cerr, dsn))
				return insp
			}
			native = converted
		}
		cfg, cerr := mysql.ParseDSN(normalizeMySQLNativeDSN(native))
		if cerr != nil {
			insp.Err = firstError(insp.Err, redactParseError(cerr, native))
			return insp
		}
		insp.Driver = "mysql"
		insp.Database = cfg.DBName
		insp.User = cfg.User
		if host, port, splitErr := net.SplitHostPort(cfg.Addr); splitErr == nil {
			insp.Host, insp.Port = host, port
		} else {
			insp.Host = cfg.Addr
		}

	case dsn == ":memory:", strings.HasPrefix(dsn, "sqlite:"), strings.HasPrefix(dsn, "file:"), isSQLitePath(dsn):
		insp.Driver = "sqlite"
		insp.Database = dsn
		return insp

	default:
		insp.Err = firstError(insp.Err, fmt.Errorf("unsupported DSN %q", RedactDSN(dsn)))
		return insp
	}

	if cred.user != nil && insp.User == "" {
		insp.User = *cred.user
	}
	return insp
}

func firstError(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

// redactParseError removes credentials from a parser error. Some parsers echo
// the DSN they were given, so the raw input is replaced with its redacted form.
// This keeps Inspection.Err safe to print from config check and describe.
func redactParseError(err error, raw string) error {
	if err == nil {
		return nil
	}
	err = redactURLError(err)
	message := err.Error()
	if redacted := RedactDSN(raw); redacted != raw {
		message = strings.ReplaceAll(message, raw, redacted)
	}
	if message == err.Error() {
		return err
	}
	return errors.New(message)
}
