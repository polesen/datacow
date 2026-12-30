package tui_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"

	"charm.land/lipgloss/v2"

	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/tui/frames"
)

// ptyApp runs the real datacow binary on a pseudo-terminal and keeps everything
// it writes, so a test can render the screen and assert on what a user sees.
//
// It replaces the expect-driven smoke script. Expect logs the bytes it sends
// alongside the bytes the program writes, which cannot be replayed through a
// terminal emulator, and its pattern matching runs in stream order, so a
// diffing renderer can put a later-asserted string earlier in the stream and
// make the check unreachable.
type ptyApp struct {
	t    *testing.T
	cmd  *exec.Cmd
	tty  *os.File
	w, h int

	mu  sync.Mutex
	buf bytes.Buffer
}

func startPtyApp(t *testing.T, bin, dsn string, w, h int, extraArgs ...string) *ptyApp {
	t.Helper()
	args := append([]string{"--connection-string=" + dsn}, extraArgs...)
	cmd := exec.Command(bin, args...)
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: uint16(h), Cols: uint16(w)})
	if err != nil {
		t.Fatalf("start %s: %v", bin, err)
	}
	p := &ptyApp{t: t, cmd: cmd, tty: tty, w: w, h: h}

	done := make(chan struct{})
	t.Cleanup(func() {
		close(done)
		_ = tty.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	go func() {
		chunk := make([]byte, 8192)
		for {
			n, err := tty.Read(chunk)
			if n > 0 {
				p.mu.Lock()
				p.buf.Write(chunk[:n])
				p.mu.Unlock()
				p.answerQueries(chunk[:n])
			}
			if err != nil {
				return
			}
			select {
			case <-done:
				return
			default:
			}
		}
	}()
	return p
}

// answerQueries replies to the terminal queries Bubble Tea sends on startup.
// A real terminal answers these; a bare PTY does not, and the program waits for
// the cursor position report before it paints.
func (p *ptyApp) answerQueries(b []byte) {
	if bytes.Contains(b, []byte("\x1b]11;?")) {
		_, _ = p.tty.Write([]byte("\x1b]11;rgb:0000/0000/0000\x1b\\"))
	}
	if bytes.Contains(b, []byte("\x1b[6n")) {
		_, _ = p.tty.Write([]byte("\x1b[1;1R"))
	}
}

func (p *ptyApp) send(s string) {
	p.t.Helper()
	if _, err := p.tty.WriteString(s); err != nil {
		p.t.Fatalf("send %q: %v", s, err)
	}
}

// screen renders the pty's output. The binary puts the pty in raw mode, which
// turns off the terminal's newline mapping, so the replay is verbatim.
func (p *ptyApp) screen() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return frames.Screen(p.buf.Bytes(), p.w, p.h)
}

func (p *ptyApp) output() []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]byte(nil), p.buf.Bytes()...)
}

// waitFor polls the rendered screen until cond holds. On failure it writes the
// last screen to .tmp/frames/ and reports the path, so a reviewer or an agent
// can read the frame the test actually saw.
func (p *ptyApp) waitFor(name string, cond func(string) bool, timeout time.Duration) {
	p.t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		s := p.screen()
		if cond(s) {
			// The condition can match a frame that is still being painted, and
			// the diff renderer writes the modal's lines before the padding that
			// clears the table behind it. Let the frame settle before writing
			// the evidence so a reviewer sees the screen, not a mid-repaint.
			time.Sleep(200 * time.Millisecond)
			writeFrame(p.t, name, p.screen())
			return
		}
		if time.Now().After(deadline) {
			path := writeFrame(p.t, name+".FAILED", s)
			p.t.Fatalf("%s: condition not met after %s; frame: %s\n%s", name, timeout, path, s)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func writeFrame(t *testing.T, name, screen string) string {
	t.Helper()
	dir := filepath.Join("..", "..", ".tmp", "frames")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	path := filepath.Join(dir, name+".txt")
	if err := os.WriteFile(path, []byte(screen), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

// exportFiles snapshots the working directory so the export step can find the
// one file the TUI created.
func exportFiles(t *testing.T) map[string]bool {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	files := make(map[string]bool, len(entries))
	for _, entry := range entries {
		files[entry.Name()] = true
	}
	return files
}

// newExportFile returns the CSV the TUI just wrote and removes it when the test
// ends.
func newExportFile(t *testing.T, before map[string]bool) string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	var found []string
	for _, entry := range entries {
		if !before[entry.Name()] && strings.HasSuffix(entry.Name(), ".csv") {
			found = append(found, entry.Name())
		}
	}
	if len(found) != 1 {
		t.Fatalf("export files = %v, want one new csv", found)
	}
	t.Cleanup(func() { _ = os.Remove(found[0]) })
	return found[0]
}

func buildBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "datacow")
	out, err := exec.Command("go", "build", "-o", bin, "../../cmd").CombinedOutput()
	if err != nil {
		t.Fatalf("build datacow: %v\n%s", err, out)
	}
	return bin
}

// TestE2E_SmokeFlow drives the real binary against datacow_sample through the
// flow docs/FEATURES.md names, asserting on the rendered screen at each step
// and writing every frame to .tmp/frames/ for review.
//
// It runs only when DATACOW_VERIFY_DSN is set, which scripts/verify-tui.sh does.
// `make test` leaves it unset: TEST_POSTGRES_DSN points at the fixture database
// tests create their own tables in, and the sample data lives elsewhere.
func TestE2E_SmokeFlow(t *testing.T) {
	dsn := os.Getenv("DATACOW_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DATACOW_VERIFY_DSN not set; run scripts/verify-tui.sh")
	}

	bin := buildBinary(t)
	app := startPtyApp(t, bin, dsn, 120, 40)

	app.waitFor("01-table-list", func(s string) bool {
		return strings.Contains(s, "filter tables") && strings.Contains(s, "api_keys")
	}, 60*time.Second)

	app.send("?")
	app.waitFor("02-help-overlay", func(s string) bool {
		return strings.Contains(s, "Keybindings")
	}, 10*time.Second)

	// A bare ESC followed immediately by another byte reads as one escape
	// sequence, so wait for the overlay to close before sending the next key.
	app.send("\x1b")
	app.waitFor("03-help-closed", func(s string) bool {
		return !strings.Contains(s, "Keybindings")
	}, 10*time.Second)

	app.send("j")
	app.waitFor("04-row-selected", func(s string) bool {
		return strings.Contains(s, "api_logs") || strings.Contains(s, "alerts")
	}, 10*time.Second)

	app.send("\r")
	app.waitFor("05-row-browser", func(s string) bool {
		return strings.Contains(s, "page 1/")
	}, 20*time.Second)

	// Refresh the current view in place: the same page stays on screen while
	// the query re-runs, and the measured duration lands above the table.
	app.send("r")
	// Let the key take effect before polling the settled screen: the previous
	// screen already contains "query took", so waiting immediately could match
	// before the refresh starts.
	time.Sleep(250 * time.Millisecond)
	app.waitFor("05b-row-refreshed", func(s string) bool {
		return strings.Contains(s, "page 1/") &&
			strings.Contains(s, "query took ") &&
			!strings.Contains(s, "querying…")
	}, 20*time.Second)

	// The TUI export reaches the same CSV writer the CLI uses. The file lands
	// in the working directory; assert it holds a header and rows, then remove it.
	before := exportFiles(t)
	app.send("x")
	app.waitFor("06-export-menu", func(s string) bool {
		return strings.Contains(s, "CSV") && strings.Contains(s, "cancel")
	}, 10*time.Second)
	app.send("c")
	app.waitFor("07-export-done", func(s string) bool {
		return strings.Contains(s, "Exported")
	}, 20*time.Second)
	exported := newExportFile(t, before)
	file, err := os.Open(exported)
	if err != nil {
		t.Fatalf("open export: %v", err)
	}
	records, err := csv.NewReader(file).ReadAll()
	_ = file.Close()
	if err != nil {
		t.Fatalf("read export: %v", err)
	}
	if len(records) < 2 {
		t.Fatalf("export has %d records, want a header and rows", len(records))
	}

	app.send("L")
	app.waitFor("08-query-log", func(s string) bool {
		return strings.Contains(s, "show all")
	}, 10*time.Second)

	app.send("\x1b")
	app.waitFor("09-query-log-closed", func(s string) bool {
		return !strings.Contains(s, "show all")
	}, 10*time.Second)

	// The terminal cursor must sit directly after the typed filter text.
	app.send("1")
	app.send("/")
	app.waitFor("10-table-filter-open", func(s string) bool {
		return strings.Contains(s, "filter tables")
	}, 10*time.Second)
	app.send("al")
	var filterScreen string
	app.waitFor("10-table-filter", func(s string) bool {
		filterScreen = s
		return strings.Contains(s, "/al")
	}, 10*time.Second)

	row, prefix := -1, ""
	for i, line := range strings.Split(filterScreen, "\n") {
		idx := strings.Index(line, "/al")
		if idx < 0 {
			continue
		}
		if row >= 0 {
			t.Fatalf("found /al on two lines, cannot tell which bar has the cursor:\n%s", filterScreen)
		}
		row = i
		prefix = line[:idx+len("/al")]
	}
	if row < 0 {
		t.Fatalf("no /al line in screen:\n%s", filterScreen)
	}
	x, y, visible := frames.Cursor(app.output(), app.w, app.h)
	if !visible || x != lipgloss.Width(prefix) || y != row {
		t.Fatalf("cursor = (%d,%d,visible=%v), want (%d,%d,visible=true). Screen:\n%s",
			x, y, visible, lipgloss.Width(prefix), row, filterScreen)
	}

	// Clear the table-list filter, then drive the query filter dialog through
	// the row browser: a quick filter from the selected cell (id = 1 on the
	// seeded sample), apply it, reopen the dialog, remove the row, and apply
	// the empty set.
	app.send("\x1b")
	app.waitFor("11-table-filter-cleared", func(s string) bool {
		return !strings.Contains(s, "/al")
	}, 10*time.Second)

	app.send("2")
	app.send("=")
	app.waitFor("12-quick-filter-open", func(s string) bool {
		return strings.Contains(s, "Filter ·") && strings.Contains(s, "+ add filter") &&
			strings.Contains(s, "tab field")
	}, 10*time.Second)

	app.send("\x13") // ctrl+s applies
	app.waitFor("13-quick-filter-applied", func(s string) bool {
		return !strings.Contains(s, "Filter ·") && strings.Contains(s, "page 1/")
	}, 30*time.Second)

	app.send("f")
	app.waitFor("14-filter-modal-open", func(s string) bool {
		return strings.Contains(s, "Filter ·") && strings.Contains(s, "+ add filter") &&
			strings.Contains(s, " id ") && strings.Contains(s, "1 row matches")
	}, 10*time.Second)

	app.send("d")
	app.waitFor("15-filter-row-removed", func(s string) bool {
		return strings.Contains(s, "Filter ·") && strings.Contains(s, "+ add filter") &&
			!strings.Contains(s, "▸ id")
	}, 10*time.Second)

	app.send("\x13") // ctrl+s applies the empty set
	app.waitFor("16-empty-filter-applied", func(s string) bool {
		return !strings.Contains(s, "Filter ·") && strings.Contains(s, "page 1/")
	}, 30*time.Second)

	app.send("Q")
}

// TestE2E_ExportFromSchemaBrowser drives the real binary against the sample
// database and exports the selected dataset straight from the table list,
// without opening the row browser. It runs under both the Postgres sample
// DSN and the SQLite DSN scripts/verify-tui.sh uses, so it asserts nothing
// about which table is selected first or what columns it has.
func TestE2E_ExportFromSchemaBrowser(t *testing.T) {
	dsn := os.Getenv("DATACOW_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DATACOW_VERIFY_DSN not set; run scripts/verify-tui.sh")
	}

	bin := buildBinary(t)
	app := startPtyApp(t, bin, dsn, 120, 40)

	app.waitFor("ex00-table-list", func(s string) bool {
		return strings.Contains(s, "filter tables") && !strings.Contains(s, "Connecting...")
	}, 60*time.Second)

	// The first table in the sample databases is seeded empty, so move one
	// row down to a table with rows. This holds for both the Postgres and
	// SQLite samples, which come from the same generator.
	app.send("j")

	before := exportFiles(t)
	app.send("x")
	app.waitFor("ex01-schema-export-menu", func(s string) bool {
		return strings.Contains(s, "CSV") && strings.Contains(s, "cancel")
	}, 10*time.Second)

	app.send("c")
	app.waitFor("ex02-schema-export-done", func(s string) bool {
		return strings.Contains(s, "Exported")
	}, 20*time.Second)

	exported := newExportFile(t, before)
	file, err := os.Open(exported)
	if err != nil {
		t.Fatalf("open export: %v", err)
	}
	records, err := csv.NewReader(file).ReadAll()
	_ = file.Close()
	if err != nil {
		t.Fatalf("read export: %v", err)
	}
	if len(records) < 2 {
		t.Fatalf("export has %d records, want a header and rows", len(records))
	}

	app.send("Q")
}

// TestE2E_TableListSortBySize drives the real binary against the sample
// database and toggles the table list into size order with s, then back to
// name order with s again. It asserts nothing about which table sorts first,
// so it holds for both the Postgres and SQLite sample databases.
func TestE2E_TableListSortBySize(t *testing.T) {
	dsn := os.Getenv("DATACOW_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DATACOW_VERIFY_DSN not set; run scripts/verify-tui.sh")
	}

	bin := buildBinary(t)
	app := startPtyApp(t, bin, dsn, 120, 40)

	app.waitFor("sz00-table-list", func(s string) bool {
		return strings.Contains(s, "filter tables") && !strings.Contains(s, "Connecting...")
	}, 60*time.Second)

	app.send("s")
	app.waitFor("sz01-sort-by-size", func(s string) bool {
		return strings.Contains(s, "sort: size") && !strings.Contains(s, "loading sizes")
	}, 20*time.Second)

	app.send("s")
	app.waitFor("sz02-name-order", func(s string) bool {
		return !strings.Contains(s, "sort: size")
	}, 10*time.Second)

	app.send("Q")
}

func TestE2E_ServerInfo(t *testing.T) {
	dsn := os.Getenv("DATACOW_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DATACOW_VERIFY_DSN not set; run scripts/verify-tui.sh")
	}

	bin := buildBinary(t)
	app := startPtyApp(t, bin, dsn, 120, 40)

	app.waitFor("sv00-table-list", func(s string) bool {
		return strings.Contains(s, "filter tables") && !strings.Contains(s, "Connecting...")
	}, 60*time.Second)

	app.send("I")
	app.waitFor("sv01-server-info", func(s string) bool {
		return strings.Contains(s, "Server Info") && strings.Contains(s, "Database") && strings.Contains(s, "Settings") && !strings.Contains(s, "loading")
	}, 20*time.Second)

	app.send("/max_conn")
	app.waitFor("sv02-server-info-filtered", func(s string) bool {
		return strings.Contains(s, "max_connections") && strings.Contains(s, "/max_conn") && !strings.Contains(s, "Collation")
	}, 20*time.Second)

	app.send("\x1b")
	app.waitFor("sv03-server-info-filter-cleared", func(s string) bool {
		return strings.Contains(s, "Server Info") && strings.Contains(s, "Collation")
	}, 10*time.Second)

	app.send("\x1b")
	app.waitFor("sv04-server-info-closed", func(s string) bool {
		return strings.Contains(s, "filter tables") && !strings.Contains(s, "Server Info")
	}, 10*time.Second)

	app.send("Q")
}

func TestE2E_TableInfoDetail(t *testing.T) {
	dsn := os.Getenv("DATACOW_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DATACOW_VERIFY_DSN not set; run scripts/verify-tui.sh")
	}

	bin := buildBinary(t)
	app := startPtyApp(t, bin, dsn, 120, 40)

	app.waitFor("ti00-table-list", func(s string) bool {
		return strings.Contains(s, "filter tables") && !strings.Contains(s, "Connecting...")
	}, 60*time.Second)

	app.send("i")
	if strings.Contains(dsn, "postgres://") {
		app.waitFor("ti01-table-info", func(s string) bool {
			return strings.Contains(s, "Table Info") && strings.Contains(s, "Access method") && strings.Contains(s, "heap") && !strings.Contains(s, "loading")
		}, 20*time.Second)
	} else {
		app.waitFor("ti01-table-info", func(s string) bool {
			return strings.Contains(s, "Table Info") && strings.Contains(s, "statistics not available")
		}, 20*time.Second)
	}

	app.send("i")
	app.waitFor("ti02-table-info-closed", func(s string) bool {
		return strings.Contains(s, "filter tables") && !strings.Contains(s, "Table Info")
	}, 10*time.Second)

	app.send("Q")
}

// TestE2E_VariablesPrompt drives the real binary against a configured SQL
// dataset whose query has a defaulted `:name` variable. It asserts the prompt
// opens with the default prefilled, the terminal cursor sits on the focused
// input, and editing the value overrides the default.
func TestE2E_VariablesPrompt(t *testing.T) {
	dsn := os.Getenv("DATACOW_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DATACOW_VERIFY_DSN not set; run scripts/verify-tui.sh")
	}

	cfgPath := filepath.Join(t.TempDir(), "datacow.yaml")
	cfg := "datasets:\n" +
		"  - name: orgs_by_plan\n" +
		"    sql: \"SELECT name FROM organizations WHERE plan = :plan\"\n" +
		"    variables:\n" +
		"      - name: plan\n" +
		"        default: pro\n"
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	bin := buildBinary(t)
	app := startPtyApp(t, bin, dsn, 120, 40, "--config="+cfgPath)

	app.waitFor("v01-table-list", func(s string) bool {
		return strings.Contains(s, "filter tables")
	}, 60*time.Second)

	// The configured SQL dataset is appended last; G selects it off the fold.
	app.send("G")
	app.waitFor("v02-dataset-selected", func(s string) bool {
		return strings.Contains(s, "orgs_by_plan")
	}, 10*time.Second)
	app.send("\r")

	app.waitFor("v03-variables-prompt", func(s string) bool {
		return strings.Contains(s, "Query variables") &&
			strings.Contains(s, "plan:") && strings.Contains(s, "> pro")
	}, 20*time.Second)

	// The terminal cursor must sit on the input row, after the prefilled value.
	scr := app.screen()
	row, col := -1, -1
	for i, line := range strings.Split(scr, "\n") {
		idx := strings.Index(line, "> pro")
		if idx < 0 {
			continue
		}
		row = i
		col = lipgloss.Width(line[:idx+len("> pro")])
		break
	}
	if row < 0 {
		t.Fatalf("no prefilled input line in prompt:\n%s", scr)
	}
	x, y, visible := frames.Cursor(app.output(), app.w, app.h)
	if !visible || x != col || y != row {
		t.Fatalf("cursor = (%d,%d,visible=%v), want (%d,%d,visible=true). Screen:\n%s",
			x, y, visible, col, row, scr)
	}

	// Replace the prefilled default with an override and run it.
	for range len("pro") {
		app.send("\x7f")
	}
	app.send("starter")
	app.waitFor("v04-override-typed", func(s string) bool {
		return strings.Contains(s, "> starter")
	}, 10*time.Second)
	app.send("\r")

	app.waitFor("v05-rows", func(s string) bool {
		return !strings.Contains(s, "Query variables") && strings.Contains(s, "page 1/")
	}, 20*time.Second)

	app.send("Q")
}

func TestE2E_ColumnPickerReorder(t *testing.T) {
	dsn := os.Getenv("DATACOW_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DATACOW_VERIFY_DSN not set; run scripts/verify-tui.sh")
	}

	bin := buildBinary(t)
	app := startPtyApp(t, bin, dsn, 120, 40)

	app.waitFor("cp01-table-list", func(s string) bool {
		return strings.Contains(s, "filter tables") && strings.Contains(s, "alerts")
	}, 60*time.Second)
	app.send("j")
	app.send("\r")
	app.waitFor("cp02-row-browser", func(s string) bool {
		return strings.Contains(s, "page 1/") && strings.Contains(s, "alerts")
	}, 20*time.Second)

	app.send("C")
	app.waitFor("cp03-picker", func(s string) bool {
		return strings.Contains(s, "Space toggle") &&
			strings.Contains(s, "[✓] id") && strings.Contains(s, "[✓] organization_id") &&
			strings.Index(s, "[✓] id") < strings.Index(s, "[✓] organization_id")
	}, 10*time.Second)

	app.send("j")
	app.waitFor("cp04-reordered", func(s string) bool {
		id := strings.Index(s, "[✓] id")
		org := strings.Index(s, "[✓] organization_id")
		return id >= 0 && org >= 0 && org < id
	}, 10*time.Second)

	app.send("\r")
	app.waitFor("cp05-confirmed", func(s string) bool {
		return !strings.Contains(s, "Space toggle") && strings.Contains(s, "cols 8/8")
	}, 20*time.Second)

	app.send("Q")
}

func TestE2E_DatabaseGroups(t *testing.T) {
	dsn := os.Getenv("DATACOW_VERIFY_DSN")
	if dsn == "" {
		t.Skip("DATACOW_VERIFY_DSN not set; run scripts/verify-tui.sh")
	}
	if !strings.HasPrefix(dsn, "postgres://") && !strings.HasPrefix(dsn, "postgresql://") {
		t.Skip("database groups need a Postgres DSN with user schemas")
	}

	// Fixtures are created in the postgres database, so the app connects
	// server-only, which lands on postgres and lists its schemas.
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse verify DSN: %v", err)
	}
	setupURL := *parsed
	setupURL.Path = "/postgres"
	setupDSN := setupURL.String()
	appURL := *parsed
	appURL.Path = "/"
	appDSN := appURL.String()

	client, err := db.ConnectWritable(setupDSN)
	if err != nil {
		t.Fatalf("connect writable: %v", err)
	}
	ctx := context.Background()
	// Registered before the app starts so LIFO cleanup kills the app
	// before the schemas are dropped.
	t.Cleanup(func() {
		for _, schema := range []string{"e2e_dgshop", "e2e_dgblog"} {
			_, _ = client.Query(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
		}
		_ = client.Close()
	})
	for _, stmt := range []string{
		"CREATE SCHEMA e2e_dgshop",
		"CREATE TABLE e2e_dgshop.orders (id int)",
		"CREATE TABLE e2e_dgshop.products (id int)",
		"CREATE SCHEMA e2e_dgblog",
		"CREATE TABLE e2e_dgblog.orders (id int)",
		"CREATE TABLE e2e_dgblog.posts (id int)",
		// Shop's summed size must beat blog's in the size-sort step below:
		// a heavily populated table against two empty ones.
		"INSERT INTO e2e_dgshop.orders SELECT g FROM generate_series(1, 100000) g",
	} {
		if _, err := client.Query(ctx, stmt); err != nil {
			t.Fatalf("setup %q: %v", stmt, err)
		}
	}

	bin := buildBinary(t)
	app := startPtyApp(t, bin, appDSN, 120, 40)

	app.waitFor("dg01-grouped-list", func(s string) bool {
		return strings.Contains(s, "▶ e2e_dgshop  (2)") &&
			strings.Contains(s, "▶ e2e_dgblog  (2)") &&
			!strings.Contains(s, "e2e_dgshop.orders")
	}, 60*time.Second)

	app.send("d")
	app.waitFor("dg02-database-picker", func(s string) bool {
		return strings.Contains(s, "Database") && strings.Contains(s, "e2e_dgshop")
	}, 10*time.Second)

	app.send("dgshop")
	app.waitFor("dg02b-picker-filtered", func(s string) bool {
		return strings.Contains(s, "e2e_dgshop") && !strings.Contains(s, "e2e_dgblog")
	}, 10*time.Second)

	app.send("\r")
	app.waitFor("dg03-scoped", func(s string) bool {
		return strings.Contains(s, "db e2e_dgshop · 2") &&
			strings.Contains(s, "d change · esc all") &&
			strings.Contains(s, "orders") &&
			!strings.Contains(s, "e2e_dgshop.orders") &&
			!strings.Contains(s, "e2e_dgblog")
	}, 10*time.Second)

	app.send("\x1b")
	app.waitFor("dg04-unscoped", func(s string) bool {
		return strings.Contains(s, "e2e_dgblog") &&
			!strings.Contains(s, "db e2e_dgshop")
	}, 10*time.Second)

	app.send("/")
	app.send("prod")
	app.waitFor("dg05-filter-single-schema", func(s string) bool {
		return strings.Contains(s, "▼ e2e_dgshop") &&
			strings.Contains(s, "products") &&
			!strings.Contains(s, "e2e_dgshop.products") &&
			!strings.Contains(s, "e2e_dgblog")
	}, 10*time.Second)

	app.send("\x1b")
	app.waitFor("dg06-filter-cleared", func(s string) bool {
		return strings.Contains(s, "e2e_dgblog") &&
			!strings.Contains(s, "/prod")
	}, 10*time.Second)

	app.waitFor("dg07-group-expanded", func(s string) bool {
		return strings.Contains(s, "▼ e2e_dgshop  (2)")
	}, 10*time.Second)
	app.send("\x1b[D")
	app.waitFor("dg08-left-collapses-group", func(s string) bool {
		return strings.Contains(s, "▶ e2e_dgshop  (2)") &&
			!strings.Contains(s, "▼ e2e_dgshop")
	}, 10*time.Second)

	app.send("s")
	app.waitFor("dg09-groups-sorted-by-size", func(s string) bool {
		shop := strings.Index(s, "▶ e2e_dgshop  (2)")
		blog := strings.Index(s, "▶ e2e_dgblog  (2)")
		return strings.Contains(s, "sort: size") &&
			shop >= 0 && blog >= 0 && shop < blog &&
			strings.Contains(s, "e2e_dgshop  (2)  ")
	}, 20*time.Second)

	app.send("s")
	app.waitFor("dg10-name-order-restored", func(s string) bool {
		return !strings.Contains(s, "sort: size")
	}, 10*time.Second)

	app.send("Q")
}
