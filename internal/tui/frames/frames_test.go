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
