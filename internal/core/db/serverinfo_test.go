package db_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/db"
)

func TestServerInfoSummary(t *testing.T) {
	tests := []struct {
		name string
		info db.ServerInfo
		want string
	}{
		{
			name: "empty",
			info: db.ServerInfo{},
			want: "",
		},
		{
			name: "postgres example",
			info: db.ServerInfo{
				Variant:     "PostgreSQL",
				Version:     "16.4",
				Database:    "app",
				CurrentUser: "alice@/secret/host",
				TimeZone:    "UTC",
				Encoding:    "UTF8",
				Collation:   "en_US.utf8",
				Extensions:  []db.ServerExtension{{Name: "pgcrypto"}, {Name: "vector"}},
				Settings:    []db.ServerSetting{{Name: "data_directory", Value: "/var/lib/postgresql/data"}},
			},
			want: "PostgreSQL 16.4, database app, timezone UTC, encoding UTF8; extensions: pgcrypto, vector",
		},
		{
			name: "variant only",
			info: db.ServerInfo{Variant: "SQLite"},
			want: "SQLite",
		},
		{
			name: "version only",
			info: db.ServerInfo{Version: "3.45.0"},
			want: "3.45.0",
		},
		{
			name: "system timezone fallback",
			info: db.ServerInfo{Variant: "MySQL", Version: "8.0.36", SystemTimeZone: "Europe/Berlin"},
			want: "MySQL 8.0.36, timezone Europe/Berlin",
		},
		{
			name: "sqlite path database shows base name only",
			info: db.ServerInfo{
				Variant:  "SQLite",
				Version:  "3.45.0",
				Database: "/home/alice/shop/app.db",
				Encoding: "UTF-8",
			},
			want: "SQLite 3.45.0, database app.db, encoding UTF-8",
		},
		{
			name: "extensions only",
			info: db.ServerInfo{Extensions: []db.ServerExtension{{Name: "fts5"}}},
			want: "extensions: fts5",
		},
		{
			name: "newlines in values collapse to one line",
			info: db.ServerInfo{
				Variant:  "PostgreSQL",
				Version:  "16.4\nbeta",
				Database: "app\ndb",
				Encoding: "UTF8",
			},
			want: "PostgreSQL 16.4 beta, database app db, encoding UTF8",
		},
		{
			name: "mysql SYSTEM timezone falls back to system timezone",
			info: db.ServerInfo{Variant: "MySQL", Version: "8.0.36", TimeZone: "SYSTEM", SystemTimeZone: "Etc/UTC"},
			want: "MySQL 8.0.36, timezone Etc/UTC",
		},
		{
			name: "mysql system timezone falls back case-insensitively",
			info: db.ServerInfo{Variant: "MySQL", Version: "8.0.36", TimeZone: "system", SystemTimeZone: "Etc/UTC"},
			want: "MySQL 8.0.36, timezone Etc/UTC",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.info.Summary(); got != tc.want {
				t.Errorf("Summary() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestServerInfoSummaryCapsExtensionsAndHidesSecrets(t *testing.T) {
	var exts []db.ServerExtension
	for i := 0; i < 11; i++ {
		exts = append(exts, db.ServerExtension{Name: fmt.Sprintf("ext%d", i)})
	}
	info := db.ServerInfo{
		Variant:     "PostgreSQL",
		Version:     "16.4",
		CurrentUser: "alice@db.internal",
		Extensions:  exts,
		Settings:    []db.ServerSetting{{Name: "ssl_key_file", Value: "/secret/key.pem"}},
	}
	got := info.Summary()
	if !strings.HasSuffix(got, "+3 more") {
		t.Errorf("Summary() = %q, want +3 more suffix", got)
	}
	for _, secret := range []string{"alice", "db.internal", "/secret/key.pem", "ssl_key_file"} {
		if strings.Contains(got, secret) {
			t.Errorf("Summary() = %q, must not contain %q", got, secret)
		}
	}
	if strings.HasSuffix(got, ".") {
		t.Errorf("Summary() = %q, must not end with a period", got)
	}
}
