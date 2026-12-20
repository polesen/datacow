package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestBuildInstallStep(t *testing.T) {
	binary := "/usr/local/bin/datacow"
	serverArgs := []string{"mcp", "--datasource", "sample"}

	cases := []struct {
		name         string
		harness      string
		scope        string
		wantArgv     []string
		wantFile     string
		wantSnippets []string
	}{
		{
			name:     "opencode user",
			harness:  "opencode",
			scope:    "user",
			wantArgv: []string{"opencode", "mcp", "add", "--global", "datacow-sample", "--", binary, "mcp", "--datasource", "sample"},
		},
		{
			name:     "opencode project",
			harness:  "opencode",
			scope:    "project",
			wantArgv: []string{"opencode", "mcp", "add", "datacow-sample", "--", binary, "mcp", "--datasource", "sample"},
		},
		{
			name:     "claude user",
			harness:  "claude",
			scope:    "user",
			wantArgv: []string{"claude", "mcp", "add", "--scope", "user", "datacow-sample", "--", binary, "mcp", "--datasource", "sample"},
		},
		{
			name:     "claude project",
			harness:  "claude",
			scope:    "project",
			wantArgv: []string{"claude", "mcp", "add", "--scope", "project", "datacow-sample", "--", binary, "mcp", "--datasource", "sample"},
		},
		{
			name:     "codex user",
			harness:  "codex",
			scope:    "user",
			wantArgv: []string{"codex", "mcp", "add", "datacow-sample", "--", binary, "mcp", "--datasource", "sample"},
		},
		{
			name:     "codex project",
			harness:  "codex",
			scope:    "project",
			wantFile: ".codex/config.toml",
			wantSnippets: []string{
				"[mcp_servers.datacow-sample]",
				`command = "/usr/local/bin/datacow"`,
				`args = ["mcp", "--datasource", "sample"]`,
			},
		},
		{
			name:     "pi user",
			harness:  "pi",
			scope:    "user",
			wantArgv: []string{"pi", "mcp", "add", "datacow-sample", "--", binary, "mcp", "--datasource", "sample"},
		},
		{
			name:     "pi project",
			harness:  "pi",
			scope:    "project",
			wantArgv: []string{"pi", "mcp", "add", "-l", "datacow-sample", "--", binary, "mcp", "--datasource", "sample"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			step, err := buildInstallStep(tc.harness, tc.scope, "datacow-sample", binary, serverArgs)
			if err != nil {
				t.Fatalf("buildInstallStep: %v", err)
			}
			if step.harness != tc.harness {
				t.Errorf("harness = %q, want %q", step.harness, tc.harness)
			}
			if tc.wantFile != "" {
				if step.argv != nil {
					t.Errorf("argv = %v, want nil for a file step", step.argv)
				}
				if step.filePath != tc.wantFile {
					t.Errorf("filePath = %q, want %q", step.filePath, tc.wantFile)
				}
				for _, snippet := range tc.wantSnippets {
					if !strings.Contains(step.fileContent, snippet) {
						t.Errorf("fileContent does not contain %q:\n%s", snippet, step.fileContent)
					}
				}
				if !strings.HasPrefix(step.display, "# .codex/config.toml\n") {
					t.Errorf("display = %q, want it to start with the .codex/config.toml comment line", step.display)
				}
				return
			}
			if !reflect.DeepEqual(step.argv, tc.wantArgv) {
				t.Errorf("argv = %v, want %v", step.argv, tc.wantArgv)
			}
			if step.display != strings.Join(tc.wantArgv, " ") {
				t.Errorf("display = %q, want %q", step.display, strings.Join(tc.wantArgv, " "))
			}
			if step.filePath != "" || step.fileContent != "" {
				t.Errorf("filePath/fileContent = %q/%q, want empty for an argv step", step.filePath, step.fileContent)
			}
		})
	}

	if _, err := buildInstallStep("bogus", "user", "datacow-sample", binary, serverArgs); err == nil {
		t.Error("buildInstallStep with an unknown harness: expected an error, got nil")
	}
}

func writeMCPInstallConfig(t *testing.T) string {
	t.Helper()
	t.Setenv("DATACOW_DATASOURCE", "")
	path := filepath.Join(t.TempDir(), "datacow.yaml")
	content := `datasources:
  - name: sample
    description: Sample shop orders and customers
    connection_string: postgres://datacow:secretpw@127.0.0.1:5432/sample
  - name: other
    connection_string: postgres://datacow@127.0.0.1:5432/other
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMCPInstallDryRunClaudeProject(t *testing.T) {
	configPath := writeMCPInstallConfig(t)
	stdout, stderr, err := runCLI(t, "--config", configPath, "mcp", "install",
		"--harness", "claude", "--scope", "project", "--datasource", "sample", "--dry-run")
	if err != nil {
		t.Fatalf("mcp install dry-run: %v\n%s", err, stderr)
	}
	for _, want := range []string{
		"claude mcp add --scope project datacow-sample",
		"--datasource sample",
		configPath,
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("dry-run output does not contain %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "secretpw") {
		t.Errorf("dry-run output leaks the connection string:\n%s", stdout)
	}
}

func TestMCPInstallDryRunSchemaOnly(t *testing.T) {
	configPath := writeMCPInstallConfig(t)
	stdout, stderr, err := runCLI(t, "--config", configPath, "mcp", "install",
		"--harness", "claude", "--scope", "project", "--datasource", "sample", "--dry-run", "--schema-only")
	if err != nil {
		t.Fatalf("mcp install dry-run schema-only: %v\n%s", err, stderr)
	}
	if !strings.Contains(stdout, "--schema-only") {
		t.Errorf("dry-run output does not contain --schema-only:\n%s", stdout)
	}
}

func TestMCPInstallDryRunCodexProjectCreatesNoFile(t *testing.T) {
	configPath := writeMCPInstallConfig(t)
	work := t.TempDir()
	t.Chdir(work)

	stdout, stderr, err := runCLI(t, "--config", configPath, "mcp", "install",
		"--harness", "codex", "--scope", "project", "--datasource", "sample", "--dry-run")
	if err != nil {
		t.Fatalf("mcp install codex dry-run: %v\n%s", err, stderr)
	}
	for _, want := range []string{"[mcp_servers.datacow-sample]", "command = ", `args = ["mcp"`} {
		if !strings.Contains(stdout, want) {
			t.Errorf("dry-run output does not contain %q:\n%s", want, stdout)
		}
	}
	if _, err := os.Stat(filepath.Join(work, ".codex", "config.toml")); !os.IsNotExist(err) {
		t.Errorf("dry-run created .codex/config.toml (stat err = %v)", err)
	}
}

func TestMCPInstallCodexProjectWritesFile(t *testing.T) {
	configPath := writeMCPInstallConfig(t)
	work := t.TempDir()
	t.Chdir(work)

	stdout, stderr, err := runCLI(t, "--config", configPath, "mcp", "install",
		"--harness", "codex", "--scope", "project", "--datasource", "sample")
	if err != nil {
		t.Fatalf("mcp install codex project: %v\n%s", err, stderr)
	}
	filePath := filepath.Join(work, ".codex", "config.toml")
	data, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("read written config: %v", err)
	}
	if !strings.Contains(string(data), "[mcp_servers.datacow-sample]") {
		t.Errorf("written config does not contain the datacow-sample table:\n%s", data)
	}
	if !strings.Contains(stdout, filePath) {
		t.Errorf("stdout does not name the written file %q:\n%s", filePath, stdout)
	}

	_, _, err = runCLI(t, "--config", configPath, "mcp", "install",
		"--harness", "codex", "--scope", "project", "--datasource", "sample")
	if err == nil {
		t.Fatal("second codex project install: expected an already-installed error, got nil")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Errorf("second install error = %q, want it to report the existing entry", err)
	}
	dataAfter, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("read config after duplicate install: %v", err)
	}
	if string(dataAfter) != string(data) {
		t.Errorf("duplicate install changed the file:\nbefore:\n%s\nafter:\n%s", data, dataAfter)
	}
}

func TestMCPInstallProjectScopeRejectsConnectionString(t *testing.T) {
	configPath := writeMCPInstallConfig(t)
	_, _, err := runCLI(t, "--config", configPath, "mcp", "install",
		"--harness", "claude", "--scope", "project",
		"--connection-string", "postgres://datacow:secretpw@127.0.0.1:5432/sample", "--dry-run")
	if err == nil {
		t.Fatal("project scope with --connection-string: expected an error, got nil")
	}
	if !strings.Contains(err.Error(), "--connection-string") {
		t.Errorf("error = %q, want it to name --connection-string", err)
	}
}

func TestMCPInstallRequiresHarness(t *testing.T) {
	configPath := writeMCPInstallConfig(t)
	_, _, err := runCLI(t, "--config", configPath, "mcp", "install",
		"--datasource", "sample", "--dry-run")
	if err == nil {
		t.Fatal("mcp install without --harness: expected an error, got nil")
	}
	if !strings.Contains(err.Error(), "--harness") {
		t.Errorf("error = %q, want it to name --harness", err)
	}
}
