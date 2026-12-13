package tui_test

import (
	"bytes"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	teatest "github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/polesen/datacow/internal/tui/frames"
)

// appTest drives the real App in a fixed-size terminal and keeps the whole
// output stream, so assertions run against the screen the renderer produced.
//
// Bubble Tea v2 writes a diff: cursor moves, single-cell rewrites, erase runs.
// A substring search over those bytes finds text only when a cell happens to be
// rewritten in one piece, so waiting on the byte stream is unreliable. The
// screen is what a user sees and what an assertion should read.
type appTest struct {
	*teatest.TestModel
	w, h int

	mu  sync.Mutex
	buf bytes.Buffer
}

func newAppTest(t *testing.T, app tea.Model, w, h int) *appTest {
	t.Helper()
	at := &appTest{w: w, h: h}
	at.TestModel = teatest.NewTestModel(t, app, teatest.WithInitialTermSize(w, h))

	// teatest hands back a bytes.Buffer, so an empty read returns io.EOF rather
	// than blocking. Poll instead of treating EOF as the end of the stream.
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	go func() {
		chunk := make([]byte, 8192)
		for {
			n, _ := at.TestModel.Output().Read(chunk)
			if n > 0 {
				at.mu.Lock()
				at.buf.Write(chunk[:n])
				at.mu.Unlock()
				continue
			}
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}()
	return at
}

// screen renders everything written so far onto the terminal and returns it as
// plain text.
func (at *appTest) screen() string {
	at.mu.Lock()
	defer at.mu.Unlock()
	return frames.ScreenMapped(at.buf.Bytes(), at.w, at.h)
}

// resize changes the terminal size and drops the output written for the old
// size, which the renderer's diff would otherwise apply to the new grid. Use it
// for tests that exercise a real resize; a test that only wants the next frame
// does not need it, because waitFor re-renders on every poll.
func (at *appTest) resize(w, h int) {
	at.mu.Lock()
	at.w, at.h = w, h
	at.buf.Reset()
	at.mu.Unlock()
	at.Send(tea.WindowSizeMsg{Width: w, Height: h})
}

// waitFor polls the rendered screen until cond holds, and fails with the last
// screen when it never does.
func (at *appTest) waitFor(t *testing.T, cond func(screen string) bool, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		s := at.screen()
		if cond(s) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("condition not met after %s. Last screen:\n%s", timeout, s)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
