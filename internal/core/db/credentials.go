package db

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/zalando/go-keyring"
)

// CredentialSource names where a datasource password may come from. Config
// validation allows at most one field to be set.
type CredentialSource struct {
	Env     string
	File    string
	Keyring string
	Helper  []string
}

// ConnectOptions carries the credential configuration from the datasource.
// Password, when non-nil, is used as-is and Credential is not consulted. It is
// how an interactive prompt hands back what the user typed.
type ConnectOptions struct {
	Credential CredentialSource
	Password   *string
	TLS        *TLSConfig
	// Trace, when set, receives one line per resolution decision. Lines name
	// sources and never contain a secret.
	Trace func(string)
}

// connectParams is what the driver constructors need after resolution.
type connectParams struct {
	cred     credential
	tls      *TLSConfig
	readOnly bool
}

// credential is a resolved value. A nil field means "leave whatever the driver
// parsed", which is not the same as an empty password. source names where the
// password came from, for diagnostics; it never contains a value.
type credential struct {
	user     *string
	password *string
	source   string
}

func resolveCredential(dsn string, src CredentialSource) (credential, error) {
	if hasDSNPassword(dsn) {
		return credential{source: "connection_string"}, nil
	}

	switch {
	case src.Env != "":
		value, ok := os.LookupEnv(src.Env)
		if !ok || value == "" {
			return credential{source: "password_env " + src.Env}, fmt.Errorf("password_env %s is empty or not set", src.Env)
		}
		return credential{password: &value, source: "password_env " + src.Env}, nil

	case src.File != "":
		value, err := readPasswordFile(src.File)
		if err != nil {
			return credential{source: "password_file " + src.File}, err
		}
		return credential{password: &value, source: "password_file " + src.File}, nil

	case src.Keyring != "":
		value, err := keyringPassword(src.Keyring)
		if err != nil {
			return credential{source: "password_keyring " + src.Keyring}, err
		}
		return credential{password: &value, source: "password_keyring " + src.Keyring}, nil

	case len(src.Helper) > 0:
		value, err := runCredentialHelper(src.Helper)
		if err != nil {
			return credential{source: "credential_helper " + src.Helper[0]}, err
		}
		return credential{password: &value, source: "credential_helper " + src.Helper[0]}, nil
	}

	// pgx resolves PGPASSWORD, PGUSER, PGPASSFILE and ~/.pgpass itself, so
	// Postgres needs nothing here. go-sql-driver resolves nothing, so the MySQL
	// compatibility net lives in this package.
	if isMySQLDSN(dsn) {
		return mysqlAmbientCredential()
	}
	return credential{source: "none"}, nil
}

// hasDSNPassword reports whether the DSN already names a password. Any DSN form
// that does wins over every configured source. The ?password= parameter is
// Postgres-only: go-sql-driver treats it as a session variable, not a credential.
func hasDSNPassword(dsn string) bool {
	if u, err := url.Parse(dsn); err == nil && u.User != nil {
		if _, ok := u.User.Password(); ok {
			return true
		}
		if isPostgresDSN(dsn) && u.Query().Has("password") {
			return true
		}
	}
	if i := strings.LastIndex(dsn, "@tcp("); i >= 0 {
		return strings.Contains(dsn[:i], ":")
	}
	return keywordPassword.MatchString(dsn)
}

func isMySQLDSN(dsn string) bool {
	return strings.HasPrefix(dsn, "mysql://") || strings.Contains(dsn, "@tcp(")
}

func readPasswordFile(path string) (string, error) {
	expanded, err := expandHome(path)
	if err != nil {
		return "", fmt.Errorf("password_file %s: %w", path, err)
	}
	info, err := os.Stat(expanded)
	if err != nil {
		return "", fmt.Errorf("password_file %s: %w", path, err)
	}
	// Mode bits mean nothing on Windows, where the ACL carries the access rule.
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm&0o077 != 0 {
			return "", fmt.Errorf("password_file %s has mode %04o, want 0600 or tighter", path, perm)
		}
	}
	data, err := os.ReadFile(expanded)
	if err != nil {
		return "", fmt.Errorf("password_file %s: %w", path, err)
	}

	value := strings.TrimSuffix(string(data), "\n")
	value = strings.TrimSuffix(value, "\r")
	if strings.ContainsAny(value, "\r\n") {
		return "", fmt.Errorf("password_file %s must contain exactly one line", path)
	}
	if value == "" {
		return "", fmt.Errorf("password_file %s is empty", path)
	}
	return value, nil
}

// keyringPassword reads service/account from the OS keychain. datacow never
// writes an item: a miss is an error, and an unusable backend is a different
// error so the message does not read like a wrong password.
func keyringPassword(key string) (string, error) {
	service, account, ok := strings.Cut(key, "/")
	if !ok || service == "" || account == "" {
		return "", fmt.Errorf("password_keyring %s must be service/account", key)
	}
	value, err := keyring.Get(service, account)
	if err != nil {
		if errors.Is(err, keyring.ErrNotFound) {
			return "", fmt.Errorf("password_keyring %s: no keychain item for service %q account %q", key, service, account)
		}
		return "", fmt.Errorf("password_keyring %s: keychain unavailable on %s: %w", key, runtime.GOOS, err)
	}
	if value == "" {
		return "", fmt.Errorf("password_keyring %s: keychain item is empty", key)
	}
	return value, nil
}

func runCredentialHelper(argv []string) (string, error) {
	if argv[0] == "" {
		return "", errors.New("credential_helper: empty command")
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if detail := strings.TrimSpace(stderr.String()); detail != "" {
			return "", fmt.Errorf("credential_helper %s: %w: %s", argv[0], err, detail)
		}
		return "", fmt.Errorf("credential_helper %s: %w", argv[0], err)
	}
	value, _, _ := strings.Cut(stdout.String(), "\n")
	value = strings.TrimSuffix(value, "\r")
	if value == "" {
		return "", fmt.Errorf("credential_helper %s printed nothing", argv[0])
	}
	return value, nil
}

// mysqlAmbientCredential mirrors the mysql client's sources, in its order.
// Absence is not an error: an unreadable ~/.my.cnf is.
func mysqlAmbientCredential() (credential, error) {
	// An empty MYSQL_PWD is treated as unset so the next source can run.
	if value, ok := os.LookupEnv("MYSQL_PWD"); ok && value != "" {
		return credential{password: &value, source: "MYSQL_PWD"}, nil
	}
	cnf, err := readMyCnf()
	if err != nil {
		return credential{}, err
	}
	if cnf.user == "" && cnf.password == "" {
		return credential{source: "none"}, nil
	}
	cred := credential{}
	if cnf.user != "" {
		cred.user = &cnf.user
	}
	if cnf.password != "" {
		cred.password = &cnf.password
		cred.source = "~/.my.cnf [client]"
	}
	return cred, nil
}

// PasswordAvailable reports whether a password can be obtained without asking
// the user. A configured source that is broken counts as available, because the
// connect error already explains it.
func PasswordAvailable(dsn string, src CredentialSource) bool {
	if hasDSNPassword(dsn) {
		return true
	}
	cred, err := resolveCredential(dsn, src)
	if err != nil {
		return true
	}
	if cred.password != nil {
		return true
	}
	if isPostgresDSN(dsn) {
		cfg, err := pgx.ParseConfig(dsn)
		return err == nil && cfg.Password != ""
	}
	return false
}

// PasswordSources lists, for a failure message, where datacow looked. The neutral
// sources come first and the vendor files second.
func PasswordSources(dsn string, src CredentialSource) []string {
	var out []string
	if src.Env != "" {
		out = append(out, "password_env "+src.Env)
	}
	if src.File != "" {
		out = append(out, "password_file "+src.File)
	}
	if src.Keyring != "" {
		out = append(out, "password_keyring "+src.Keyring)
	}
	if len(src.Helper) > 0 {
		out = append(out, "credential_helper "+src.Helper[0])
	}
	if isMySQLDSN(dsn) {
		out = append(out, "MYSQL_PWD", "~/.my.cnf [client]")
	} else if isPostgresDSN(dsn) {
		out = append(out, "PGPASSWORD", "~/.pgpass")
	}
	return out
}

// IsAuthError reports whether err is the server rejecting the credential, as
// opposed to an unreachable host or a bad DSN. Only that case is worth prompting
// for a password.
func IsAuthError(err error) bool {
	if err == nil {
		return false
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "28P01" || pgErr.Code == "28000"
	}
	var myErr *mysql.MySQLError
	if errors.As(err, &myErr) {
		return myErr.Number == 1045 || myErr.Number == 1698
	}
	return false
}

func isPostgresDSN(dsn string) bool {
	return strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://")
}

func expandHome(path string) (string, error) {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, strings.TrimPrefix(path, "~")), nil
}
