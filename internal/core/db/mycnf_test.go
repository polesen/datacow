package db

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseMyCnf(t *testing.T) {
	data := `
# a comment
[client]
user = datacow
password = "p@ss:word"

[mysqld]
user = ignored
password = ignored

[client]
port = 3306
`
	got := parseMyCnf(data)
	if got.user != "datacow" {
		t.Fatalf("user = %q, want datacow", got.user)
	}
	if got.password != "p@ss:word" {
		t.Fatalf("password = %q, want the quoted value without quotes", got.password)
	}
}

func TestParseMyCnf_OnlyClientSection(t *testing.T) {
	got := parseMyCnf("[mysqld]\npassword = nope\n")
	if got.password != "" {
		t.Fatalf("password = %q, want empty", got.password)
	}
}

func TestReadMyCnf_MissingFileIsNotAnError(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	got, err := readMyCnf()
	if err != nil {
		t.Fatalf("missing ~/.my.cnf returned an error: %v", err)
	}
	if got.user != "" || got.password != "" {
		t.Fatalf("expected empty config, got %+v", got)
	}
}

func TestReadMyCnf_ReadsHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, ".my.cnf"), []byte("[client]\nuser=u\npassword=p\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := readMyCnf()
	if err != nil {
		t.Fatal(err)
	}
	if got.user != "u" || got.password != "p" {
		t.Fatalf("got %+v", got)
	}
}
