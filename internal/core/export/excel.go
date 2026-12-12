package export

import (
	"fmt"
	"io"

	"github.com/polesen/datacow/internal/core/db"
	"github.com/xuri/excelize/v2"
)

// excelWriter builds one sheet in memory and writes the workbook on Finish.
// excelize keeps the whole sheet in memory, so peak memory grows with the row
// count.
type excelWriter struct {
	f     *excelize.File
	w     io.Writer
	sheet string
	names []string
	row   int
}

func newExcelWriter(w io.Writer) *excelWriter {
	f := excelize.NewFile()
	return &excelWriter{f: f, w: w, sheet: f.GetSheetName(0), row: 1}
}

func (x *excelWriter) Columns(cols []db.Column) error {
	x.names = make([]string, len(cols))
	for i, col := range cols {
		x.names[i] = col.Name
		if err := x.setCell(i, col.Name); err != nil {
			return fmt.Errorf("write header: %w", err)
		}
	}
	x.row++
	return nil
}

func (x *excelWriter) Row(row map[string]any) error {
	for i, col := range x.names {
		if err := x.setCell(i, row[col]); err != nil {
			return fmt.Errorf("write cell: %w", err)
		}
	}
	x.row++
	return nil
}

func (x *excelWriter) setCell(column int, value any) error {
	if b, ok := value.([]byte); ok {
		value = string(b)
	}
	// CoordinatesToCellName rejects a row past 1,048,576 or a column past
	// 16,384, so the sheet limit surfaces as a normal export error.
	cell, err := excelize.CoordinatesToCellName(column+1, x.row)
	if err != nil {
		return err
	}
	return x.f.SetCellValue(x.sheet, cell, value)
}

// Finish writes the workbook and releases the temp files excelize holds.
func (x *excelWriter) Finish() error {
	defer func() { _ = x.f.Close() }() // Close only removes temp files; the workbook is already written
	return x.f.Write(x.w)
}
