package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/config"
)

func skillShowOutput(t *testing.T) string {
	t.Helper()
	stdout, stderr, err := runCLI(t, "skill", "show")
	if err != nil {
		t.Fatalf("skill show: %v\n%s", err, stderr)
	}
	return stdout
}

func TestSkillShow(t *testing.T) {
	stdout := skillShowOutput(t)
	for _, want := range []string{
		"name: datacow",
		"description:",
		version,
		"datacow mcp",
		"datacow mcp install",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("skill show output missing %q:\n%s", want, stdout)
		}
	}
}

func TestSkillInstallDefaultsAndCheck(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("HOME", filepath.Join(dir, "home"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg"))

	show := skillShowOutput(t)

	stdout, stderr, err := runCLI(t, "skill", "install")
	if err != nil {
		t.Fatalf("skill install: %v\n%s", err, stderr)
	}
	agentsPath := filepath.Join(dir, ".agents", "skills", "datacow", "SKILL.md")
	claudePath := filepath.Join(dir, ".claude", "skills", "datacow", "SKILL.md")
	for _, want := range []string{"installed " + agentsPath, "installed " + claudePath} {
		if !strings.Contains(stdout, want) {
			t.Errorf("install output missing %q:\n%s", want, stdout)
		}
	}
	for _, path := range []string{agentsPath, claudePath} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read installed %s: %v", path, err)
		}
		if string(raw) != show {
			t.Errorf("installed %s differs from skill show output", path)
		}
		schemaPath := filepath.Join(filepath.Dir(path), "config.schema.json")
		rawSchema, err := os.ReadFile(schemaPath)
		if err != nil {
			t.Fatalf("read installed schema %s: %v", schemaPath, err)
		}
		if string(rawSchema) != string(config.SchemaJSON()) {
			t.Errorf("installed schema %s differs from config.SchemaJSON()", schemaPath)
		}
	}

	stdout, stderr, err = runCLI(t, "skill", "install")
	if err != nil {
		t.Fatalf("second skill install: %v\n%s", err, stderr)
	}
	for _, want := range []string{"current " + agentsPath, "current " + claudePath} {
		if !strings.Contains(stdout, want) {
			t.Errorf("second install output missing %q:\n%s", want, stdout)
		}
	}

	if _, stderr, err := runCLI(t, "skill", "check"); err != nil {
		t.Fatalf("skill check on current copies: %v\n%s", err, stderr)
	}

	if err := os.Remove(claudePath); err != nil {
		t.Fatalf("remove installed skill: %v", err)
	}
	stdout, _, err = runCLI(t, "skill", "check")
	if err == nil || exitCode(err) != exitRuntime {
		t.Fatalf("check after delete: got %v, want runtime exit %d", err, exitRuntime)
	}
	if !strings.Contains(stdout, "missing "+claudePath) {
		t.Errorf("check after delete output missing the missing line:\n%s", stdout)
	}
}

func TestSkillInstallUserScope(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	t.Chdir(dir)
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg"))

	stdout, stderr, err := runCLI(t, "skill", "install", "--scope", "user", "--harness", "claude")
	if err != nil {
		t.Fatalf("skill install --scope user: %v\n%s", err, stderr)
	}
	wantPath := filepath.Join(home, ".claude", "skills", "datacow", "SKILL.md")
	if !strings.Contains(stdout, "installed "+wantPath) {
		t.Errorf("user install output missing %q:\n%s", wantPath, stdout)
	}
	if _, err := os.Stat(wantPath); err != nil {
		t.Fatalf("stat user-installed skill: %v", err)
	}
}

func TestSkillInstallCommaSeparatedHarnesses(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	if _, stderr, err := runCLI(t, "skill", "install", "--harness", "agents,claude"); err != nil {
		t.Fatalf("skill install --harness agents,claude: %v\n%s", err, stderr)
	}
	for _, path := range []string{
		filepath.Join(dir, ".agents", "skills", "datacow", "SKILL.md"),
		filepath.Join(dir, ".claude", "skills", "datacow", "SKILL.md"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("stat %s: %v", path, err)
		}
	}
}

func TestSkillInstallDryRun(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("HOME", filepath.Join(dir, "home"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg"))

	claudePath := filepath.Join(dir, ".claude", "skills", "datacow", "SKILL.md")
	stdout, stderr, err := runCLI(t, "skill", "install", "--harness", "Claude", "--dry-run")
	if err != nil {
		t.Fatalf("skill install --dry-run: %v\n%s", err, stderr)
	}
	if !strings.Contains(stdout, "would install "+claudePath) {
		t.Errorf("dry-run output missing the would-install line:\n%s", stdout)
	}
	if _, err := os.Stat(claudePath); !os.IsNotExist(err) {
		t.Fatalf("dry-run created the skill file (stat err = %v)", err)
	}

	if _, stderr, err := runCLI(t, "skill", "install", "--harness", "claude"); err != nil {
		t.Fatalf("skill install: %v\n%s", err, stderr)
	}
	if stdout, _, err := runCLI(t, "skill", "install", "--harness", "claude", "--dry-run"); err != nil || !strings.Contains(stdout, "current "+claudePath) {
		t.Fatalf("dry-run on current copy = %v, output:\n%s", err, stdout)
	}

	f, err := os.OpenFile(claudePath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open installed skill: %v", err)
	}
	if _, err := f.WriteString("hand edit\n"); err != nil {
		t.Fatalf("append to installed skill: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close installed skill: %v", err)
	}
	stdout, _, err = runCLI(t, "skill", "install", "--harness", "claude", "--dry-run")
	if err == nil || exitCode(err) != exitRuntime {
		t.Fatalf("dry-run on modified copy: got %v, want runtime exit %d", err, exitRuntime)
	}
	if !strings.Contains(stdout, "refused "+claudePath+" (modified)") {
		t.Errorf("dry-run output missing the refused line:\n%s", stdout)
	}
	if raw, err := os.ReadFile(claudePath); err != nil || !strings.HasSuffix(string(raw), "hand edit\n") {
		t.Fatalf("dry-run changed the modified file (err = %v)", err)
	}

	stdout, _, err = runCLI(t, "skill", "install", "--harness", "claude", "--dry-run", "--force")
	if err != nil {
		t.Fatalf("dry-run --force on modified copy: %v", err)
	}
	if !strings.Contains(stdout, "would install "+claudePath) {
		t.Errorf("dry-run --force output missing the would-install line:\n%s", stdout)
	}
}

func TestSkillUnknownScopeAndHarnessAreUsage(t *testing.T) {
	t.Chdir(t.TempDir())

	if _, _, err := runCLI(t, "skill", "install", "--scope", "bogus"); err == nil || exitCode(err) != exitUsage {
		t.Errorf("unknown scope: got %v, want exit %d", err, exitUsage)
	}
	if _, _, err := runCLI(t, "skill", "check", "--scope", "bogus"); err == nil || exitCode(err) != exitUsage {
		t.Errorf("check unknown scope: got %v, want exit %d", err, exitUsage)
	}
	if _, _, err := runCLI(t, "skill", "install", "--harness", "bogus"); err == nil || exitCode(err) != exitUsage {
		t.Errorf("unknown harness: got %v, want exit %d", err, exitUsage)
	}
}

func TestSkillCheckModifiedRefusalAndForce(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("HOME", filepath.Join(dir, "home"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg"))

	if _, stderr, err := runCLI(t, "skill", "install", "--harness", "agents"); err != nil {
		t.Fatalf("skill install: %v\n%s", err, stderr)
	}
	path := filepath.Join(dir, ".agents", "skills", "datacow", "SKILL.md")

	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open installed skill: %v", err)
	}
	if _, err := f.WriteString("hand edit\n"); err != nil {
		t.Fatalf("append to installed skill: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close installed skill: %v", err)
	}

	stdout, _, err := runCLI(t, "skill", "check", "--harness", "agents")
	if err == nil || exitCode(err) != exitRuntime {
		t.Fatalf("check after edit: got %v, want runtime exit %d", err, exitRuntime)
	}
	if !strings.Contains(stdout, "modified "+path) {
		t.Errorf("check output missing the modified line:\n%s", stdout)
	}

	if _, _, err := runCLI(t, "skill", "install", "--harness", "agents"); err == nil || exitCode(err) != exitRuntime {
		t.Fatalf("install over modified copy: got %v, want runtime exit %d", err, exitRuntime)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read after refusal: %v", err)
	}
	if !strings.HasSuffix(string(raw), "hand edit\n") {
		t.Error("refused install changed the modified file")
	}

	if _, stderr, err := runCLI(t, "skill", "install", "--harness", "agents", "--force"); err != nil {
		t.Fatalf("skill install --force: %v\n%s", err, stderr)
	}
	if _, stderr, err := runCLI(t, "skill", "check", "--harness", "agents"); err != nil {
		t.Fatalf("skill check after --force: %v\n%s", err, stderr)
	}
}
