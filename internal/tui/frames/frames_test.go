package frames

import "testing"

func TestCursor(t *testing.T) {
	cases := []struct {
		name    string
		out     string
		x, y    int
		visible bool
	}{
		{
			name:    "positioned and shown",
			out:     "hello\nworld\n\x1b[4;6H\x1b[?25h",
			x:       5,
			y:       3,
			visible: true,
		},
		{
			name:    "hidden",
			out:     "hello\n\x1b[?25l",
			x:       5,
			y:       1,
			visible: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			x, y, visible := Cursor([]byte(tc.out), 20, 10)
			if x != tc.x || y != tc.y || visible != tc.visible {
				t.Fatalf("Cursor = (%d,%d,visible=%v), want (%d,%d,visible=%v)",
					x, y, visible, tc.x, tc.y, tc.visible)
			}
		})
	}
}

func TestScreenNewlineModes(t *testing.T) {
	out := []byte("hello\nworld")
	if got, want := Screen(out, 10, 2), "hello\n     world"; got != want {
		t.Fatalf("Screen = %q, want %q", got, want)
	}
	if got, want := ScreenMapped(out, 10, 2), "hello\nworld"; got != want {
		t.Fatalf("ScreenMapped = %q, want %q", got, want)
	}
}

// A CR before the LF puts the erase run at column 1 and wipes the text to its
// left.
func TestScreenKeepsColumnAtBareLF(t *testing.T) {
	out := "\x1b[2;1Hbbbbbbbbbb" + // row 1 text that must survive
		"\x1b[1;1HAAAAAAAAAA" + // fill row 0
		"\n\x08\x08\x1b[3X" // down, back two, erase three

	if got, want := Screen([]byte(out), 10, 2), "AAAAAAAAAA\nbbbbbbb"; got != want {
		t.Fatalf("Screen = %q, want %q", got, want)
	}
}
