package config

import (
	"path/filepath"
	"testing"
)

func TestMacOSFallbackPath(t *testing.T) {
	dir := filepath.Join("/home", "user", "Library", "Application Support")
	cases := []struct {
		name string
		goos string
		dir  string
		want string
		ok   bool
	}{
		{name: "darwin with dir", goos: "darwin", dir: dir, want: filepath.Join(dir, "datacow", "config.yaml"), ok: true},
		{name: "linux yields none", goos: "linux", dir: dir, ok: false},
		{name: "windows yields none", goos: "windows", dir: dir, ok: false},
		{name: "empty goos yields none", goos: "", dir: dir, ok: false},
		{name: "darwin with empty dir yields none", goos: "darwin", dir: "", ok: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := macOSFallbackPath(tc.goos, tc.dir)
			if ok != tc.ok || got != tc.want {
				t.Fatalf("macOSFallbackPath(%q, %q) = (%q, %v), want (%q, %v)", tc.goos, tc.dir, got, ok, tc.want, tc.ok)
			}
		})
	}
}
