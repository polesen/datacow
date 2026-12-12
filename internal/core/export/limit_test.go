package export

import (
	"io"
	"strings"
	"testing"

	"github.com/polesen/datacow/internal/core/db"
)

// The sheet has 1,048,576 rows; row 1 holds the header, so the first row past
// the limit fails the export instead of silently dropping data.
func TestExcelRowLimitIsAnError(t *testing.T) {
	w := newExcelWriter(io.Discard)
	if err := w.Columns([]db.Column{{Name: "id"}}); err != nil {
		t.Fatalf("header: %v", err)
	}
	w.row = 1_048_577

	err := w.Row(map[string]any{"id": 1})
	if err == nil {
		t.Fatal("row past the Excel limit should fail")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "limit") {
		t.Errorf("error does not mention the limit: %v", err)
	}
}
