package excelizex

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/cyclonevox/excelizex/layout"
	"github.com/xuri/excelize/v2"
)

const errorColumnHeader = "错误原因"

// RowError describes one failed row.
type RowError struct {
	Row      int
	RawCells []string
	Messages []string
}

// Result collects row-level errors during read.
type Result struct {
	SheetName    string
	Notice       string
	Headers      []string
	layout       layout.Layout
	dataStartRow int
	headerRow    int
	headerEndRow int

	mu       sync.Mutex
	errors   []RowError
	complete bool
}

func newResult(sheet string, lyt layout.Layout) *Result {
	start, end := lyt.HeaderRows()

	return &Result{
		SheetName:    sheet,
		layout:       lyt,
		dataStartRow: lyt.DataStartRow(),
		headerRow:    start,
		headerEndRow: end,
	}
}

func (r *Result) setHeaders(headers []string) {
	r.Headers = append([]string(nil), headers...)
}

func (r *Result) setNotice(text string) {
	r.Notice = text
}

func (r *Result) addError(row int, cells []string, msgs ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.errors = append(r.errors, RowError{
		Row:      row,
		RawCells: append([]string(nil), cells...),
		Messages: append([]string(nil), msgs...),
	})
}

// Errors returns a deep copy of collected row errors (including RawCells and
// Messages), sorted stably by Excel row number.
func (r *Result) Errors() []RowError {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]RowError, len(r.errors))
	for i, e := range r.errors {
		out[i] = RowError{
			Row:      e.Row,
			RawCells: append([]string(nil), e.RawCells...),
			Messages: append([]string(nil), e.Messages...),
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Row < out[j].Row
	})

	return out
}

// HasErrors reports whether any row errors were collected.
func (r *Result) HasErrors() bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	return len(r.errors) > 0
}

// Complete reports whether the read scanned every data row to normal completion.
// Partial results from FailFast aborts or context cancellation return false and
// are rejected by WriteErrors.
func (r *Result) Complete() bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.complete
}

func (r *Result) markComplete() {
	r.mu.Lock()
	r.complete = true
	r.mu.Unlock()
}

// WriteErrors rewrites the sheet keeping only failed rows and appending an error column.
// It refuses partial results from FailFast aborts or context cancellation before
// deleting any data rows. Existing error columns are updated in place, and the
// upper/merged header rows, notice row and original failed-row cell styles are
// preserved.
func (wb *Workbook) WriteErrors(res *Result) error {
	if res == nil || !res.HasErrors() {
		return nil
	}
	if !res.Complete() {
		return fmt.Errorf("write errors: incomplete scan result; refusing to rewrite sheet")
	}
	wb.mu.Lock()
	defer wb.mu.Unlock()
	if wb.f == nil {
		return fmt.Errorf("workbook: closed")
	}

	sheet := res.SheetName
	rows, err := wb.f.GetRows(sheet)
	if err != nil {
		return fmt.Errorf("write errors: get rows: %w", err)
	}
	headers := append([]string(nil), res.Headers...)
	if len(headers) == 0 {
		return fmt.Errorf("write errors: missing headers")
	}
	errs := res.Errors()
	leafRow := res.headerEndRow
	if leafRow < 1 {
		leafRow = res.headerRow
	}
	if leafRow < 1 || leafRow > len(rows) {
		return fmt.Errorf("write errors: header row out of range")
	}
	leafCells := rows[leafRow-1]
	width := len(headers)
	for len(leafCells) > 0 && strings.TrimSpace(leafCells[len(leafCells)-1]) == "" {
		leafCells = leafCells[:len(leafCells)-1]
	}
	if len(leafCells) > width {
		width = len(leafCells)
	}
	errIdx := -1
	for i, c := range leafCells {
		if strings.TrimSpace(c) == errorColumnHeader {
			errIdx = i
			break
		}
	}
	appended := false
	if errIdx < 0 {
		errIdx = width
		for _, e := range errs {
			if len(e.RawCells) > errIdx {
				errIdx = len(e.RawCells)
			}
		}
		appended = true
	}
	if errIdx+1 > width {
		width = errIdx + 1
	}
	errCol, err := excelize.ColumnNumberToName(errIdx + 1)
	if err != nil {
		return err
	}

	type failedRow struct {
		errRow RowError
		cells  []string
		styles []int
	}
	failed := make([]failedRow, 0, len(errs))
	for _, e := range errs {
		rowWidth := width
		if len(e.RawCells) > rowWidth {
			rowWidth = len(e.RawCells)
		}
		styles := make([]int, rowWidth)
		for col := 0; col < rowWidth; col++ {
			addr, err := excelize.CoordinatesToCellName(col+1, e.Row)
			if err != nil {
				return fmt.Errorf("write errors: style cell: %w", err)
			}
			styleID, err := wb.f.GetCellStyle(sheet, addr)
			if err != nil {
				return fmt.Errorf("write errors: get style: %w", err)
			}
			styles[col] = styleID
		}
		failed = append(failed, failedRow{
			errRow: e,
			cells:  padRow(e.RawCells, rowWidth),
			styles: styles,
		})
	}

	var headerAddr string
	if appended {
		headerAddr, err = excelize.JoinCellName(errCol, leafRow)
		if err != nil {
			return err
		}
		if err := wb.f.SetCellStr(sheet, headerAddr, errorColumnHeader); err != nil {
			return fmt.Errorf("write errors: set header: %w", err)
		}
	}
	if err := wb.removeDataRows(sheet, res.dataStartRow, len(rows)); err != nil {
		return err
	}

	writeRow := res.dataStartRow
	for _, fr := range failed {
		addr, err := excelize.JoinCellName("A", writeRow)
		if err != nil {
			return err
		}
		if err := wb.f.SetSheetRow(sheet, addr, &fr.cells); err != nil {
			return fmt.Errorf("write errors: set row: %w", err)
		}
		msgAddr, err := excelize.JoinCellName(errCol, writeRow)
		if err != nil {
			return err
		}
		if err := wb.f.SetCellStr(sheet, msgAddr, strings.Join(fr.errRow.Messages, "; ")); err != nil {
			return fmt.Errorf("write errors: set error cell: %w", err)
		}
		if err := applyFailedRowStyles(wb.f, sheet, writeRow, fr.styles); err != nil {
			return err
		}
		writeRow++
	}

	return nil
}

func applyFailedRowStyles(f *excelize.File, sheet string, row int, styles []int) error {
	for col := 0; col < len(styles); {
		styleID := styles[col]
		end := col
		for end+1 < len(styles) && styles[end+1] == styleID {
			end++
		}
		if styleID != 0 {
			from, err := excelize.CoordinatesToCellName(col+1, row)
			if err != nil {
				return fmt.Errorf("write errors: style cell: %w", err)
			}
			to, err := excelize.CoordinatesToCellName(end+1, row)
			if err != nil {
				return fmt.Errorf("write errors: style cell: %w", err)
			}
			if err := f.SetCellStyle(sheet, from, to, styleID); err != nil {
				return fmt.Errorf("write errors: set style: %w", err)
			}
		}
		col = end + 1
	}

	return nil
}

func (wb *Workbook) removeDataRows(sheet string, startRow, totalRows int) error {
	for row := totalRows; row >= startRow; row-- {
		if err := wb.f.RemoveRow(sheet, row); err != nil {
			return fmt.Errorf("write errors: remove row %d: %w", row, err)
		}
	}

	return nil
}

func padRow(cells []string, width int) []string {
	if len(cells) >= width {
		out := make([]string, width)
		copy(out, cells[:width])

		return out
	}
	out := make([]string, width)
	copy(out, cells)

	return out
}

// DataStartRow returns the 1-based data start row captured from layout.
func (r *Result) DataStartRow() int {
	return r.dataStartRow
}

// HeaderRow returns the 1-based header start row.
func (r *Result) HeaderRow() int {
	return r.headerRow
}

// StringRow converts row number to excelize row reference helper.
func StringRow(n int) string {
	return strconv.Itoa(n)
}
