package db

import (
	"errors"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
)

const redactedPassword = "xxxxx"

// keywordPassword matches a pgx keyword/value password argument, quoted or not.
var keywordPassword = regexp.MustCompile(`(?i)(^|\s)(sslpassword|password)=('(?:[^'\\]|\\.)*'|\S*)`)

// RedactDSN returns s safe to show in a status bar, an error, or a log.
//
// It understands URL DSNs, native MySQL DSNs, pgx keyword/value DSNs, and local
// file paths. Anything else is replaced whole, because there is no way to tell
// which part of it is a secret.
func RedactDSN(s string) string {
	if s == "" {
		return ""
	}
	if u, err := url.Parse(s); err == nil && u.User != nil {
		if _, has := u.User.Password(); has {
			u.User = url.UserPassword(u.User.Username(), redactedPassword)
		}
		if q := u.Query(); q.Has("password") {
			q.Set("password", redactedPassword)
			u.RawQuery = q.Encode()
		}
		return u.String()
	}
	if i := strings.LastIndex(s, "@tcp("); i >= 0 {
		return redactUserinfo(s, i)
	}
	// Native MySQL unix-socket DSNs look like user:pass@unix(/path)/db, and the
	// path can end in .db, so this check has to come before the path check.
	if at := strings.LastIndex(s, "@"); at > 0 {
		if colon := strings.IndexByte(s[:at], ':'); colon >= 0 {
			return s[:colon+1] + redactedPassword + s[at:]
		}
	}
	if out, ok := redactKeywordPassword(s); ok {
		return out
	}
	if looksLikePath(s) {
		return s
	}
	return "[connection string hidden]"
}

// redactUserinfo replaces the password in a native MySQL DSN's user:pass part.
// at is the index of the "@tcp(" that starts the address.
func redactUserinfo(s string, at int) string {
	userinfo := s[:at]
	colon := strings.IndexByte(userinfo, ':')
	if colon < 0 {
		return s
	}
	return userinfo[:colon+1] + redactedPassword + s[at:]
}

func redactKeywordPassword(s string) (string, bool) {
	if !keywordPassword.MatchString(s) {
		return s, false
	}
	return keywordPassword.ReplaceAllString(s, "${1}${2}="+redactedPassword), true
}

func looksLikePath(s string) bool {
	switch strings.ToLower(filepath.Ext(s)) {
	case ".db", ".sqlite", ".sqlite3":
		return true
	}
	return s == ":memory:" || strings.HasPrefix(s, "file:") || strings.HasPrefix(s, "sqlite:")
}

// redactURLError rebuilds a *url.Error so its URL field carries no credential.
// url.Parse echoes the whole input, which is the leak this closes.
func redactURLError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return &url.Error{Op: ue.Op, URL: RedactDSN(ue.URL), Err: ue.Err}
	}
	return err
}
