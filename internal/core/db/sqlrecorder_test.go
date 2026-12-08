package db

import (
	"context"
	"testing"
)

func TestRecordQueryCopiesArgs(t *testing.T) {
	rec := &sqlRecorder{}
	ctx := context.WithValue(context.Background(), sqlRecorderKey{}, rec)

	args := []any{"orders"}
	finish := recordQuery(ctx, "SELECT 1", args)
	args[0] = "mutated"
	finish()

	if len(rec.statements) != 1 {
		t.Fatalf("want 1 statement, got %d", len(rec.statements))
	}
	if got := rec.statements[0].Args[0]; got != "orders" {
		t.Errorf("recorded arg = %v, want orders", got)
	}
}

// BenchmarkRecordQuery measures the work added to the query goroutine per SQL
// statement when a recorder is present. The file write runs on the sink's
// writer goroutine and is not part of this number.
func BenchmarkRecordQuery(b *testing.B) {
	rec := &sqlRecorder{}
	ctx := context.WithValue(context.Background(), sqlRecorderKey{}, rec)
	args := []any{"orders"}
	const sql = "SELECT name, type FROM pragma_table_list WHERE schema = 'main'"

	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		finish := recordQuery(ctx, sql, args)
		finish()
		if i%1024 == 0 {
			rec.statements = rec.statements[:0]
		}
	}
}
