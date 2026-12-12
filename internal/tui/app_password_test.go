package tui_test

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	teatest "github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/polesen/datacow/internal/core/config"
	"github.com/polesen/datacow/internal/tui"
)

// TestAC_PasswordPrompt_NoCredential drives the multi-datasource path: the picker
// has no password, the server rejects the empty credential, and the app asks.
func TestAC_PasswordPrompt_NoCredential(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse TEST_POSTGRES_DSN: %v", err)
	}
	password, _ := u.User.Password()
	u.User = url.User(u.User.Username())

	// Keep ambient pgx sources out of the test: with either one set, datacow has a
	// credential and never asks.
	t.Setenv("PGPASSWORD", "")
	t.Setenv("PGPASSFILE", filepath.Join(t.TempDir(), "absent"))

	datasources := []config.DatasourceConfig{
		{Name: "testdb", ConnectionString: u.String()},
		{Name: "other", ConnectionString: "postgres://other.invalid/db"},
	}
	app := tui.New(tui.Config{Version: "test", Datasources: datasources}, nil, nil)
	tm := newAppTest(t, app, 160, 40)

	tm.waitFor(t, func(screen string) bool {
		return strings.Contains(screen, "Datasources")
	}, 5*time.Second)

	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	tm.waitFor(t, func(screen string) bool {
		return strings.Contains(screen, "Password") && strings.Contains(screen, "Connect to testdb")
	}, 10*time.Second)

	tm.Type(password)

	// Wait for the field to render the typed value as a mask, then prove the
	// plaintext is not in it. The whole screen contains "datacow" as the app
	// name, so the field line is the only place worth checking.
	tm.waitFor(t, func(screen string) bool {
		line := passwordFieldLine(screen)
		return line != "" && strings.ContainsAny(line, "•*·")
	}, 5*time.Second)

	field := passwordFieldLine(tm.screen())
	if field == "" {
		t.Fatal("password field not found")
	}
	if strings.Contains(field, password) {
		t.Fatalf("typed password appears in the field:\n%s", field)
	}

	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	tm.waitFor(t, func(screen string) bool {
		return strings.Contains(screen, "1 Tables")
	}, 10*time.Second)

	_ = tm.Quit()
	tm.WaitFinished(t, teatest.WithFinalTimeout(3*time.Second))
}

// passwordFieldLine returns the rendered input line of the password panel, or "".
func passwordFieldLine(screen string) string {
	lines := strings.Split(screen, "\n")
	for i, line := range lines {
		if strings.Contains(line, "Password") && strings.Contains(line, "╭") && i+1 < len(lines) {
			return lines[i+1]
		}
	}
	return ""
}
