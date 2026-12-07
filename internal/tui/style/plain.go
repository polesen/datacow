package style

import "github.com/charmbracelet/x/ansi"

// Plain returns s with every ANSI escape sequence removed, leaving the layout.
//
// Lip Gloss v2 made Style a pure value: Render always emits full-fidelity
// colour and leaves downsampling to whoever writes to the terminal. A test that
// asserts on what a frame says, or a frame dump an agent reads, therefore has to
// take the styling off first. v1 hid this by sniffing for a TTY and emitting
// nothing when there wasn't one.
func Plain(s string) string {
	return ansi.Strip(s)
}
