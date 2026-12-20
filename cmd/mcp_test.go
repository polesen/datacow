package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// AC: datacow mcp with no connection configured fails before it writes
// anything. Stdout belongs to the MCP transport, so a failed start must
// leave it empty.
func TestAC_MCPNoConnectionFailsBeforeProtocol(t *testing.T) {
	t.Setenv("DATACOW_DATASOURCE", "")
	path := filepath.Join(t.TempDir(), "datacow.yaml")
	if err := os.WriteFile(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	stdout, stderr, err := runCLI(t, "--config", path, "mcp")
	if err == nil {
		t.Fatal("mcp with no connection: expected an error, got nil")
	}
	if stdout != "" {
		t.Errorf("mcp with no connection wrote to stdout:\n%s", stdout)
	}
	if strings.Contains(stderr, "jsonrpc") {
		t.Errorf("mcp with no connection emitted protocol output:\n%s", stderr)
	}
}
