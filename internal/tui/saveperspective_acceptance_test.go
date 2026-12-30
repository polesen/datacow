package tui_test

// App integration acceptance tests for the Save Table View as Perspective feature.
// All tests require TEST_POSTGRES_DSN and skip when it is unset.
//
// Coverage:
//   AC01: end-to-end save              → TestAC_AC01_SavePerspectiveEndToEnd
//   AC02: schema explorer refresh      → TestAC_AC02_SchemaExplorerRefresh
//   AC03: navigate to perspective      → TestAC_AC03_NavigateToPerspective
//   AC04: P pre-filled on perspective  → TestAC_AC04_PPrefilledOnPerspective
//   AC05: zero-config file creation    → TestAC_AC05_ZeroConfigFileCreation
//   AC06: table list recovers (not "connecting") after save while row browser focused → TestAC_AC06_TableListRecoveryAfterSave

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	teatest "github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/polesen/datacow/internal/core/config"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/tui"
)

const acWait = 10 * time.Second

// connectAndSetupACTable connects to the DB, creates a test table with one row,
// and registers a combined cleanup defer (drop + close) that callers must invoke.
// Returns the connected client and a cleanup function.
func connectAndSetupACTable(t *testing.T, dsn, tableName string) (db.Client, func()) {
	t.Helper()
	client, err := db.ConnectWritable(dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	ctx := context.Background()
	_, _ = client.Query(ctx, "DROP TABLE IF EXISTS "+tableName)
	if _, err := client.Query(ctx, "CREATE TABLE "+tableName+" (id SERIAL PRIMARY KEY, val TEXT)"); err != nil {
		_ = client.Close()
		t.Fatalf("create table %s: %v", tableName, err)
	}
	if _, err := client.Query(ctx, "INSERT INTO "+tableName+" (val) VALUES ('hello')"); err != nil {
		_ = client.Close()
		t.Fatalf("insert into %s: %v", tableName, err)
	}
	cleanup := func() {
		_, _ = client.Query(ctx, "DROP TABLE IF EXISTS "+tableName)
		_ = client.Close()
	}
	return client, cleanup
}

// navigateToTable waits for tableName to appear in the list, then opens it in the row browser
// by pressing Enter and waits for the row browser pane header to show the table.
func navigateToTable(t *testing.T, tm *appTest, tableName string) {
	t.Helper()
	tm.waitFor(t, func(screen string) bool {
		return strings.Contains(screen, tableName)
	}, acWait)

	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	tm.waitFor(t, func(screen string) bool {
		return strings.Contains(screen, "2 "+tableName) && strings.Contains(screen, "page 1/")
	}, acWait)
}

// AC01: Load a table into the row browser, press P, type a name, press Enter.
// Assert: overlay closes and "Saved to <path>" appears in the view.
func TestAC_AC01_SavePerspectiveEndToEnd(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}

	const tableName = "sp_ac01_test"
	client, cleanup := connectAndSetupACTable(t, dsn, tableName)
	defer cleanup()

	configPath := filepath.Join(t.TempDir(), "datacow.yaml")
	app := tui.New(tui.Config{ConnectionString: dsn, Version: "test", ConfigPath: configPath}, client, nil)
	tm := newAppTest(t, app, 160, 40)

	navigateToTable(t, tm, tableName)

	// Press P to open the save-perspective overlay.
	tm.Send(tea.KeyPressMsg{Code: 'P', Text: "P"})
	tm.waitFor(t, func(screen string) bool {
		return strings.Contains(screen, "Save perspective")
	}, 5*time.Second)

	// Type the perspective name.
	for _, r := range "My View" {
		tm.Send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}

	// Confirm.
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	// Assert overlay closed and status line shows "Saved to".
	tm.waitFor(t, func(screen string) bool {
		return !strings.Contains(screen, "Save perspective") && strings.Contains(screen, "Saved to")
	}, acWait)

	_ = tm.Quit()
	tm.WaitFinished(t, teatest.WithFinalTimeout(3*time.Second))
}

// AC02: After saving a perspective (pre-seeded in config), the table list shows an
// expand indicator for the parent table and, after expanding, contains the perspective name.
func TestAC_AC02_SchemaExplorerRefresh(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}

	const tableName = "sp_ac02_test"
	client, cleanup := connectAndSetupACTable(t, dsn, tableName)
	defer cleanup()

	// Pre-populate config with a perspective so the resolver includes it on start.
	configPath := filepath.Join(t.TempDir(), "datacow.yaml")
	p := config.PerspectiveConfig{Name: "My View"}
	if err := config.AppendPerspective(configPath, "", tableName, p); err != nil {
		t.Fatalf("pre-seed perspective: %v", err)
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	app := tui.New(tui.Config{
		ConnectionString: dsn,
		Version:          "test",
		ConfigPath:       configPath,
		ConfigDatasets:   cfg.Datasets,
	}, client, nil)
	tm := newAppTest(t, app, 160, 40)

	// Wait for the table list to show the table.
	tm.waitFor(t, func(screen string) bool {
		return strings.Contains(screen, tableName)
	}, acWait)

	// Expand the parent table via Right key.
	tm.Send(tea.KeyPressMsg{Code: tea.KeyRight})

	// Perspective name must appear after expansion.
	tm.waitFor(t, func(screen string) bool {
		return strings.Contains(screen, "My View")
	}, 5*time.Second)

	_ = tm.Quit()
	tm.WaitFinished(t, teatest.WithFinalTimeout(3*time.Second))
}

// AC03: Navigate to a perspective sub-line and press Enter.
// Assert the row browser shows the filter pill from the perspective's preset.
func TestAC_AC03_NavigateToPerspective(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}

	const tableName = "sp_ac03_test"
	client, cleanup := connectAndSetupACTable(t, dsn, tableName)
	defer cleanup()

	// Insert a second row that must NOT appear after the filter is applied.
	ctx := context.Background()
	if _, err := client.Query(ctx, "INSERT INTO "+tableName+" (val) VALUES ('world')"); err != nil {
		t.Fatalf("insert second row: %v", err)
	}

	// Pre-seed a perspective with a filter that matches only the first row.
	configPath := filepath.Join(t.TempDir(), "datacow.yaml")
	p := config.PerspectiveConfig{
		Name: "Filtered View",
		Filters: []config.FilterConfig{
			{Column: "val", Operator: "=", Value: "hello"},
		},
	}
	if err := config.AppendPerspective(configPath, "", tableName, p); err != nil {
		t.Fatalf("pre-seed perspective: %v", err)
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	app := tui.New(tui.Config{
		ConnectionString: dsn,
		Version:          "test",
		ConfigPath:       configPath,
		ConfigDatasets:   cfg.Datasets,
	}, client, nil)
	tm := newAppTest(t, app, 160, 40)

	// Wait for table to appear.
	tm.waitFor(t, func(screen string) bool {
		return strings.Contains(screen, tableName)
	}, acWait)

	// Right — expand the table.
	tm.Send(tea.KeyPressMsg{Code: tea.KeyRight})

	// Wait for the perspective sub-line to appear.
	tm.waitFor(t, func(screen string) bool {
		return strings.Contains(screen, "Filtered View")
	}, 5*time.Second)

	// One Down brings the cursor from the table to the perspective.
	// (Deduplication means the same table no longer appears twice.)
	tm.Send(tea.KeyPressMsg{Code: tea.KeyDown})

	// Enter — open the perspective in the row browser.
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	// The row browser must show the filter pill AND the matching row ("hello")
	// while the non-matching row ("world") must be absent — proving the filter runs.
	tm.waitFor(t, func(screen string) bool {
		return strings.Contains(screen, "hello") && !strings.Contains(screen, "world")
	}, acWait)

	_ = tm.Quit()
	tm.WaitFinished(t, teatest.WithFinalTimeout(3*time.Second))
}

// AC04: With a perspective open in the row browser, pressing P opens the save overlay
// pre-filled with the perspective name. Confirming saves/updates the perspective.
func TestAC_AC04_PPrefilledOnPerspective(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}

	const tableName = "sp_ac04_test"
	client, cleanup := connectAndSetupACTable(t, dsn, tableName)
	defer cleanup()

	// Pre-seed a perspective.
	configPath := filepath.Join(t.TempDir(), "datacow.yaml")
	p := config.PerspectiveConfig{Name: "My Saved View"}
	if err := config.AppendPerspective(configPath, "", tableName, p); err != nil {
		t.Fatalf("pre-seed perspective: %v", err)
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	app := tui.New(tui.Config{
		ConnectionString: dsn,
		Version:          "test",
		ConfigPath:       configPath,
		ConfigDatasets:   cfg.Datasets,
	}, client, nil)
	tm := newAppTest(t, app, 160, 40)

	tm.waitFor(t, func(screen string) bool {
		return strings.Contains(screen, tableName)
	}, acWait)

	// Expand, navigate to perspective, open it.
	tm.Send(tea.KeyPressMsg{Code: tea.KeyRight})
	tm.waitFor(t, func(screen string) bool {
		return strings.Contains(screen, "My Saved View")
	}, 5*time.Second)
	tm.Send(tea.KeyPressMsg{Code: tea.KeyDown})
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	// Wait for the row browser to finish loading the perspective. The title
	// ("2 My Saved View") renders while the query is still in flight, and keys
	// are dropped during loading, so also require the loaded "page 1/" signal.
	tm.waitFor(t, func(screen string) bool {
		return strings.Contains(screen, "2 My Saved View") && strings.Contains(screen, "page 1/")
	}, acWait)

	// Press P — must open the overlay pre-filled with "My Saved View".
	tm.Send(tea.KeyPressMsg{Code: 'P', Text: "P"})
	tm.waitFor(t, func(screen string) bool {
		return strings.Contains(screen, "Save perspective") && strings.Contains(screen, "My Saved View")
	}, 5*time.Second)

	// Confirm with the same name — this re-saves/updates the perspective.
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	tm.waitFor(t, func(screen string) bool {
		return !strings.Contains(screen, "Save perspective") && strings.Contains(screen, "Saved to")
	}, acWait)

	_ = tm.Quit()
	tm.WaitFinished(t, teatest.WithFinalTimeout(3*time.Second))
}

// AC05: Start with ConfigPath="" and HOME pointing to a temp dir.
// After saving a perspective, the config file exists and Load() returns the perspective.
func TestAC_AC05_ZeroConfigFileCreation(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}

	const tableName = "sp_ac05_test"
	client, cleanup := connectAndSetupACTable(t, dsn, tableName)
	defer cleanup()

	// Redirect HOME, XDG_CONFIG_HOME, and APPDATA to temp-based values so the
	// per-user config path is isolated on every OS. The absolute
	// XDG_CONFIG_HOME is the canonical path on every OS, so HOME and
	// APPDATA do not change where a zero-config save goes.
	tmpHome := t.TempDir()
	tmpXDG := t.TempDir()
	t.Setenv("HOME", tmpHome)
	t.Setenv("XDG_CONFIG_HOME", tmpXDG)
	t.Setenv("APPDATA", filepath.Join(tmpHome, "AppData", "Roaming"))
	expectedConfigPath := filepath.Join(tmpXDG, "datacow", "config.yaml")

	// Start the app with no ConfigPath (zero-config mode).
	app := tui.New(tui.Config{ConnectionString: dsn, Version: "test"}, client, nil)
	tm := newAppTest(t, app, 160, 40)

	navigateToTable(t, tm, tableName)

	// Press P → type name → Enter.
	tm.Send(tea.KeyPressMsg{Code: 'P', Text: "P"})
	tm.waitFor(t, func(screen string) bool {
		return strings.Contains(screen, "Save perspective")
	}, 5*time.Second)

	for _, r := range "Zero Config View" {
		tm.Send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	// Wait for "Saved to" to confirm save succeeded.
	tm.waitFor(t, func(screen string) bool {
		return strings.Contains(screen, "Saved to")
	}, acWait)

	_ = tm.Quit()
	tm.WaitFinished(t, teatest.WithFinalTimeout(3*time.Second))

	// Assert the config file exists at the expected location.
	if _, err := os.Stat(expectedConfigPath); os.IsNotExist(err) {
		t.Fatalf("expected config file to be created at %s", expectedConfigPath)
	}

	// Load the config and verify the perspective is in it.
	cfg, err := config.Load(expectedConfigPath)
	if err != nil {
		t.Fatalf("Load config: %v", err)
	}
	var found bool
	for _, ds := range cfg.Datasets {
		for _, p := range ds.Perspectives {
			if p.Name == "Zero Config View" {
				found = true
			}
		}
	}
	if !found {
		t.Errorf("perspective 'Zero Config View' not found in saved config at %s: %+v", expectedConfigPath, cfg)
	}
}

// AC06: After saving a perspective while the row browser has focus, the table list must
// recover — it must NOT stay stuck showing "Connecting..." forever.
// Regression test for the bug where TablesLoadedMsg was only routed when focus==focusTables.
func TestAC_AC06_TableListRecoveryAfterSave(t *testing.T) {
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TEST_POSTGRES_DSN not set")
	}

	const tableName = "sp_ac06_test"
	client, cleanup := connectAndSetupACTable(t, dsn, tableName)
	defer cleanup()

	configPath := filepath.Join(t.TempDir(), "datacow.yaml")
	app := tui.New(tui.Config{ConnectionString: dsn, Version: "test", ConfigPath: configPath}, client, nil)
	tm := newAppTest(t, app, 160, 40)

	// Navigate to the table — focus is now on the row browser.
	navigateToTable(t, tm, tableName)

	// Save a perspective while the row browser has focus.
	tm.Send(tea.KeyPressMsg{Code: 'P', Text: "P"})
	tm.waitFor(t, func(screen string) bool {
		return strings.Contains(screen, "Save perspective")
	}, 5*time.Second)
	for _, r := range "Recovery View" {
		tm.Send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})

	tm.waitFor(t, func(screen string) bool {
		return strings.Contains(screen, "Saved to")
	}, acWait)

	// The table list must NOT be stuck showing "Connecting..." — it must show the table name.
	// If the fix is absent, the table list would stay in loading state forever.
	tm.waitFor(t, func(screen string) bool {
		return strings.Contains(screen, tableName) && !strings.Contains(screen, "Connecting")
	}, acWait)

	_ = tm.Quit()
	tm.WaitFinished(t, teatest.WithFinalTimeout(3*time.Second))
}
