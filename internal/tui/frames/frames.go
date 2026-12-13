// Package frames replays a Bubble Tea output stream through a terminal emulator
// and returns the screen it produces.
//
// Bubble Tea v2 renders with a diffing renderer: it moves the cursor, rewrites
// only the cells that changed, and erases runs with escape sequences. The byte
// stream is therefore not a frame, and a substring search over it finds text
// only when a cell happens to be rewritten in one piece. Feeding the stream to
// an emulator reconstructs the screen a user would actually see, which is what
// both assertions and a reviewing agent need.
package frames

import (
	"io"

	"charm.land/cvt"
)

// newEmulator builds an emulator sized w×h and drains its read side, where it
// answers terminal queries (cursor position, background colour). Nothing reads
// those replies, and the pipe is unbuffered, so the first reply write would block.
func newEmulator(width, height int) *cvt.Emulator {
	e := cvt.NewEmulator(width, height)
	go func() { _, _ = io.Copy(io.Discard, e) }()
	return e
}

// Screen renders out onto a width×height terminal and returns the resulting
// screen as plain text, one line per row. Styling is dropped: the result is the
// layout, not the colours.
//
// Replay is verbatim: a bare LF moves down and keeps the column, which is what
// a terminal in raw mode does. Use ScreenMapped for a stream whose renderer
// assumed the terminal would turn the LF into a line break at column 1.
func Screen(out []byte, width, height int) string {
	return screen(out, width, height, false)
}

// ScreenMapped is Screen for a renderer that assumed the terminal maps a bare
// LF to CRLF. Bubble Tea turns that assumption on when it cannot see a tty on
// input, as under teatest, and then counts a bare LF as a move to column 1.
func ScreenMapped(out []byte, width, height int) string {
	return screen(out, width, height, true)
}

func screen(out []byte, width, height int, mapNewline bool) string {
	e := newEmulator(width, height)
	defer func() { _ = e.Close() }()

	if mapNewline {
		out = withCarriageReturns(out)
	}
	_, _ = e.Write(out)
	return e.String()
}

// Cursor renders out onto a width×height terminal and returns where the emulator
// left the cursor and whether it is visible.
func Cursor(out []byte, width, height int) (x, y int, visible bool) {
	e := newEmulator(width, height)
	defer func() { _ = e.Close() }()

	_, _ = e.Write(out)
	pos := e.CursorPosition()
	return pos.X, pos.Y, !e.CursorHidden()
}

// withCarriageReturns makes the newline mapping a raw-mode terminal does not do.
//
// A renderer in Bubble Tea's newline-mapping mode ends a line with a bare LF and
// counts the cursor as having reached column 1. The emulator keeps the column,
// so the CR the mapping implies has to be supplied.
func withCarriageReturns(out []byte) []byte {
	fixed := make([]byte, 0, len(out)+len(out)/16)
	for i, b := range out {
		if b == '\n' && (i == 0 || out[i-1] != '\r') {
			fixed = append(fixed, '\r')
		}
		fixed = append(fixed, b)
	}
	return fixed
}
