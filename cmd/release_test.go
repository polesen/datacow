package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type releaseRepo struct {
	work   string
	bare   string
	script string
}

func setupReleaseRepoHeadPastV020(t *testing.T) releaseRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	script, err := filepath.Abs("../scripts/release.sh")
	if err != nil {
		t.Fatalf("resolve script: %v", err)
	}

	dir := t.TempDir()
	bare := filepath.Join(dir, "origin.git")
	work := filepath.Join(dir, "work")
	gitRun(t, dir, "init", "-q", "--bare", bare)
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatalf("create work repo dir: %v", err)
	}
	gitRun(t, work, "init", "-q", "-b", "main")
	gitRun(t, work, "config", "user.email", "test@example.com")
	gitRun(t, work, "config", "user.name", "test")
	gitRun(t, work, "remote", "add", "origin", bare)

	gitCommit(t, work, "initial")
	gitRun(t, work, "-c", "tag.gpgSign=false", "tag", "v0.2.0")
	gitRun(t, work, "push", "-q", "origin", "main")
	gitRun(t, work, "push", "-q", "origin", "v0.2.0")

	gitCommit(t, work, "next")
	gitRun(t, work, "push", "-q", "origin", "main")

	return releaseRepo{work: work, bare: bare, script: script}
}

func runRelease(t *testing.T, r releaseRepo, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("bash", append([]string{r.script}, args...)...)
	cmd.Dir = r.work
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func gitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func remoteTagSHA(t *testing.T, r releaseRepo, tag string) string {
	t.Helper()
	return gitOutput(t, r.bare, "rev-parse", tag+"^{commit}")
}

func TestReleaseScript(t *testing.T) {
	for _, tt := range []struct {
		name string
		run  func(t *testing.T, r releaseRepo)
	}{
		{
			name: "dry run patch",
			run: func(t *testing.T, r releaseRepo) {
				out, err := runRelease(t, r, "patch", "--dry-run")
				if err != nil {
					t.Fatalf("release patch --dry-run: %v\n%s", err, out)
				}
				if !strings.Contains(out, "v0.2.1") {
					t.Fatalf("output %q does not name v0.2.1", out)
				}
				if !strings.Contains(out, "dry-run: no tag created") {
					t.Fatalf("output %q lacks the dry-run line", out)
				}
				if got := gitOutput(t, r.work, "tag", "--list", "v0.2.1"); got != "" {
					t.Fatalf("dry run created local tag %q", got)
				}
			},
		},
		{
			name: "dry run minor",
			run: func(t *testing.T, r releaseRepo) {
				out, err := runRelease(t, r, "minor", "--dry-run")
				if err != nil {
					t.Fatalf("release minor --dry-run: %v\n%s", err, out)
				}
				if !strings.Contains(out, "v0.3.0") {
					t.Fatalf("output %q does not name v0.3.0", out)
				}
			},
		},
		{
			name: "dry run major",
			run: func(t *testing.T, r releaseRepo) {
				out, err := runRelease(t, r, "major", "--dry-run")
				if err != nil {
					t.Fatalf("release major --dry-run: %v\n%s", err, out)
				}
				if !strings.Contains(out, "v1.0.0") {
					t.Fatalf("output %q does not name v1.0.0", out)
				}
			},
		},
		{
			name: "dry run explicit prerelease",
			run: func(t *testing.T, r releaseRepo) {
				out, err := runRelease(t, r, "0.3.0-rc1", "--dry-run")
				if err != nil {
					t.Fatalf("release 0.3.0-rc1 --dry-run: %v\n%s", err, out)
				}
				if !strings.Contains(out, "v0.3.0-rc1") {
					t.Fatalf("output %q does not name v0.3.0-rc1", out)
				}
			},
		},
		{
			name: "dry run explicit not greater fails",
			run: func(t *testing.T, r releaseRepo) {
				out, err := runRelease(t, r, "0.2.0", "--dry-run")
				if err == nil {
					t.Fatalf("release 0.2.0 --dry-run succeeded:\n%s", out)
				}
			},
		},
		{
			name: "dry run explicit leading zero fails",
			run: func(t *testing.T, r releaseRepo) {
				out, err := runRelease(t, r, "01.2.3", "--dry-run")
				if err == nil {
					t.Fatalf("release 01.2.3 --dry-run succeeded:\n%s", out)
				}
			},
		},
		{
			name: "dry run explicit bogus fails",
			run: func(t *testing.T, r releaseRepo) {
				out, err := runRelease(t, r, "banana", "--dry-run")
				if err == nil {
					t.Fatalf("release banana --dry-run succeeded:\n%s", out)
				}
			},
		},
		{
			name: "dirty tree fails",
			run: func(t *testing.T, r releaseRepo) {
				if err := os.WriteFile(filepath.Join(r.work, "untracked.txt"), []byte("x\n"), 0o644); err != nil {
					t.Fatalf("write untracked file: %v", err)
				}
				out, err := runRelease(t, r, "patch", "--dry-run")
				if err == nil {
					t.Fatalf("release on a dirty tree succeeded:\n%s", out)
				}
				if !strings.Contains(out, "dirty") {
					t.Fatalf("output %q does not say the tree is dirty", out)
				}
			},
		},
		{
			name: "ahead of origin fails",
			run: func(t *testing.T, r releaseRepo) {
				gitCommit(t, r.work, "unpushed")
				out, err := runRelease(t, r, "patch", "--dry-run")
				if err == nil {
					t.Fatalf("release ahead of origin succeeded:\n%s", out)
				}
			},
		},
		{
			name: "topic branch fails",
			run: func(t *testing.T, r releaseRepo) {
				gitRun(t, r.work, "checkout", "-q", "-b", "topic")
				out, err := runRelease(t, r, "patch", "--dry-run")
				if err == nil {
					t.Fatalf("release on a topic branch succeeded:\n%s", out)
				}
			},
		},
		{
			name: "full run pushes tag to origin at head",
			run: func(t *testing.T, r releaseRepo) {
				out, err := runRelease(t, r, "0.2.1", "--skip-build")
				if err != nil {
					t.Fatalf("release 0.2.1 --skip-build: %v\n%s", err, out)
				}
				head := gitOutput(t, r.work, "rev-parse", "HEAD")
				if got := remoteTagSHA(t, r, "v0.2.1"); got != head {
					t.Fatalf("remote v0.2.1 points at %s, want HEAD %s", got, head)
				}
			},
		},
		{
			name: "resume pushes a pre-created local tag",
			run: func(t *testing.T, r releaseRepo) {
				gitRun(t, r.work, "-c", "tag.gpgSign=false", "tag", "-a", "v0.2.1", "-m", "release v0.2.1")
				out, err := runRelease(t, r, "0.2.1", "--skip-build")
				if err != nil {
					t.Fatalf("resume run: %v\n%s", err, out)
				}
				head := gitOutput(t, r.work, "rev-parse", "HEAD")
				if got := remoteTagSHA(t, r, "v0.2.1"); got != head {
					t.Fatalf("remote v0.2.1 points at %s, want HEAD %s", got, head)
				}
			},
		},
		{
			name: "resume after a crashed patch run",
			run: func(t *testing.T, r releaseRepo) {
				gitRun(t, r.work, "-c", "tag.gpgSign=false", "tag", "-a", "v0.2.1", "-m", "release v0.2.1")
				out, err := runRelease(t, r, "patch", "--skip-build")
				if err != nil {
					t.Fatalf("resume patch run: %v\n%s", err, out)
				}
				head := gitOutput(t, r.work, "rev-parse", "HEAD")
				if got := remoteTagSHA(t, r, "v0.2.1"); got != head {
					t.Fatalf("remote v0.2.1 points at %s, want HEAD %s", got, head)
				}
			},
		},
		{
			name: "rerun after remote tag fails as already released",
			run: func(t *testing.T, r releaseRepo) {
				if out, err := runRelease(t, r, "0.2.1", "--skip-build"); err != nil {
					t.Fatalf("first release: %v\n%s", err, out)
				}
				out, err := runRelease(t, r, "0.2.1", "--skip-build")
				if err == nil {
					t.Fatalf("rerun after the tag was pushed succeeded:\n%s", out)
				}
				if !strings.Contains(out, "already released") {
					t.Fatalf("output %q does not say already released", out)
				}
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.run(t, setupReleaseRepoHeadPastV020(t))
		})
	}
}
