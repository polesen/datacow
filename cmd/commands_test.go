package main

import (
	"encoding/json"
	"strings"
	"testing"
)

type listedCommand struct {
	Command string `json:"command"`
	Short   string `json:"short"`
	Flags   []struct {
		Name      string `json:"name"`
		Shorthand string `json:"shorthand,omitempty"`
		Type      string `json:"type"`
		Usage     string `json:"usage"`
		Default   string `json:"default,omitempty"`
	} `json:"flags"`
}

func TestCommandsListJSON(t *testing.T) {
	stdout, stderr, err := runCLI(t, "commands", "list", "-o", "json")
	if err != nil {
		t.Fatalf("commands list -o json: %v\n%s", err, stderr)
	}
	var entries []listedCommand
	if err := json.Unmarshal([]byte(stdout), &entries); err != nil {
		t.Fatalf("commands list -o json does not parse: %v\n%s", err, stdout)
	}
	byPath := make(map[string]listedCommand, len(entries))
	for _, entry := range entries {
		byPath[entry.Command] = entry
	}
	for _, want := range []string{"datacow query", "datacow mcp", "datacow skill install"} {
		if _, ok := byPath[want]; !ok {
			t.Errorf("commands list is missing %q", want)
		}
	}
	query, ok := byPath["datacow query"]
	if !ok {
		t.Fatal("commands list is missing datacow query")
	}
	hasFilter := false
	for _, flag := range query.Flags {
		if flag.Name == "filter" {
			hasFilter = true
		}
	}
	if !hasFilter {
		t.Errorf("datacow query flags do not include filter: %+v", query.Flags)
	}
	if _, ok := byPath["datacow help"]; ok {
		t.Error("commands list includes the help command")
	}
	if _, ok := byPath["datacow completion"]; ok {
		t.Error("commands list includes the completion command")
	}
}

func TestCommandsListPipedDefaultIsJSONLines(t *testing.T) {
	setTerminal(t, false)

	stdout, stderr, err := runCLI(t, "commands", "list")
	if err != nil {
		t.Fatalf("commands list piped: %v\n%s", err, stderr)
	}
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	for _, line := range lines {
		var entry listedCommand
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("piped line does not parse as JSON: %v\n%s", err, line)
		}
		if entry.Command == "" {
			t.Fatalf("piped line has no command: %s", line)
		}
	}
}

func TestCommandsListUnknownFormatIsUsage(t *testing.T) {
	_, _, err := runCLI(t, "commands", "list", "-o", "yaml")
	if err == nil || exitCode(err) != exitUsage {
		t.Fatalf("unknown format: got %v, want exit %d", err, exitUsage)
	}
	for _, want := range []string{"table", "json", "jsonl"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("unknown format error %q does not mention %q", err.Error(), want)
		}
	}
}
