package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestVersionScript(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	script, err := filepath.Abs("../scripts/version.sh")
	if err != nil {
		t.Fatalf("resolve script: %v", err)
	}

	tests := []struct {
		name  string
		setup func(t *testing.T, dir string)
		want  string
	}{
		{
			name: "no tag",
			setup: func(t *testing.T, dir string) {
				gitCommit(t, dir, "initial")
			},
			want: "dev",
		},
		{
			name: "head on tag",
			setup: func(t *testing.T, dir string) {
				gitCommit(t, dir, "release")
				gitRun(t, dir, "-c", "tag.gpgSign=false", "tag", "v0.2.0")
			},
			want: "0.2.0",
		},
		{
			name: "commit after tag",
			setup: func(t *testing.T, dir string) {
				gitCommit(t, dir, "release")
				gitRun(t, dir, "-c", "tag.gpgSign=false", "tag", "v0.2.0")
				gitCommit(t, dir, "next")
			},
			want: "0.3.0-dev",
		},
		{
			name: "head on prerelease tag",
			setup: func(t *testing.T, dir string) {
				gitCommit(t, dir, "release")
				gitRun(t, dir, "-c", "tag.gpgSign=false", "tag", "v0.3.0-rc1")
			},
			want: "0.3.0-rc1",
		},
		{
			name: "commit after prerelease tag",
			setup: func(t *testing.T, dir string) {
				gitCommit(t, dir, "release")
				gitRun(t, dir, "-c", "tag.gpgSign=false", "tag", "v0.3.0-rc1")
				gitCommit(t, dir, "next")
			},
			want: "0.3.0-dev",
		},
		{
			name: "only a non-release tag",
			setup: func(t *testing.T, dir string) {
				gitCommit(t, dir, "release")
				gitRun(t, dir, "-c", "tag.gpgSign=false", "tag", "randomtag")
			},
			want: "dev",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			gitRun(t, dir, "init", "-q")
			tt.setup(t, dir)

			cmd := exec.Command("bash", script)
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("run version script: %v\n%s", err, out)
			}
			if got := strings.TrimSpace(string(out)); got != tt.want {
				t.Fatalf("version = %q, want %q", got, tt.want)
			}
		})
	}
}

func gitCommit(t *testing.T, dir, msg string) {
	t.Helper()
	gitRun(t, dir, "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", msg)
}

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}
