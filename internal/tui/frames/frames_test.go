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
			x:       0,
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

// TestScreenKeepsColumnAtBareLF is the frame from PR #102's quick filter, cut
// down to the sequence that corrupted it. The renderer filled row 0, moved down
// with a bare LF, walked back two cells, and erased three. Inserting a CR before
// the LF put that erase run at column 1 and wiped row 1's text to its left.
func TestScreenKeepsColumnAtBareLF(t *testing.T) {
	out := "\x1b[2;1Hbbbbbbbbbb" + // row 1 text that must survive
		"\x1b[1;1HAAAAAAAAAA" + // fill row 0
		"\n\x08\x08\x1b[3X" // down, back two, erase three

	if got, want := Screen([]byte(out), 10, 2), "AAAAAAAAAA\nbbbbbbb"; got != want {
		t.Fatalf("Screen = %q, want %q", got, want)
	}
}
