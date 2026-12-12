package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenTraceLog_PrivateAndAppends(t *testing.T) {
	path := filepath.Join(t.TempDir(), "debug.log")
	if err := os.WriteFile(path, []byte("stale\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	write, closeFn := openTraceLog(path)
	if write == nil {
		t.Fatal("trace writer is nil")
	}
	write("prod: credential: password_env DATACOW_PW")
	closeFn()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("mode = %04o, want 0600", got)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "stale") {
		t.Fatal("existing content was truncated")
	}
	if !strings.Contains(string(data), "credential: password_env DATACOW_PW") {
		t.Fatalf("line missing from log: %q", data)
	}
}

func TestOpenTraceLog_Disabled(t *testing.T) {
	write, closeFn := openTraceLog("")
	if write != nil {
		t.Fatal("expected no writer for an empty path")
	}
	closeFn()
}
