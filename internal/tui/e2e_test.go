package tui_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"

	"charm.land/lipgloss/v2"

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

func startPtyApp(t *testing.T, bin, dsn string, w, h int) *ptyApp {
	t.Helper()
	cmd := exec.Command(bin, "--connection-string="+dsn)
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
			writeFrame(p.t, name, s)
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

	app.send("L")
	app.waitFor("06-query-log", func(s string) bool {
		return strings.Contains(s, "s: show all")
	}, 10*time.Second)

	app.send("\x1b")
	app.waitFor("07-query-log-closed", func(s string) bool {
		return !strings.Contains(s, "s: show all")
	}, 10*time.Second)

	// The terminal cursor must sit directly after the typed filter text.
	app.send("1")
	app.send("/")
	app.waitFor("08-table-filter-open", func(s string) bool {
		return strings.Contains(s, "filter tables")
	}, 10*time.Second)
	app.send("al")
	var filterScreen string
	app.waitFor("08-table-filter", func(s string) bool {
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

	app.send("Q")
}
