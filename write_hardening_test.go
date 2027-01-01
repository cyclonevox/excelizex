package excelizex_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"

	excelizex "github.com/cyclonevox/excelizex"
	"github.com/cyclonevox/excelizex/layout"
	"github.com/cyclonevox/excelizex/schema"
	"github.com/xuri/excelize/v2"
)

func prbAssertArchiveXMLValid(t *testing.T, buf *bytes.Buffer) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	for _, f := range zr.File {
		name := strings.ToLower(f.Name)
		if !strings.HasSuffix(name, ".xml") && !strings.HasSuffix(name, ".rels") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		data, readErr := io.ReadAll(rc)
		_ = rc.Close()
		if readErr != nil {
			t.Fatalf("read %s: %v", f.Name, readErr)
		}
		dec := xml.NewDecoder(bytes.NewReader(data))
		dec.Strict = true
		for {
			if _, err := dec.Token(); err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				t.Fatalf("invalid XML in %s: %v", f.Name, err)
			}
		}
	}
}

func prbSaveAndReopen(t *testing.T, wb *excelizex.Workbook) *excelizex.Workbook {
	t.Helper()
	var buf bytes.Buffer
	if err := wb.Save(&buf); err != nil {
		t.Fatalf("Save: %v", err)
	}
	prbAssertArchiveXMLValid(t, &buf)
	out, err := excelizex.Open(&buf)
	if err != nil {
		t.Fatalf("Open saved workbook: %v", err)
	}
	t.Cleanup(func() { _ = out.Close() })

	return out
}

func prbSeedOldSheet(t *testing.T) (*excelizex.Workbook, [][]string) {
	t.Helper()
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	before := [][]string{{"旧表头", "旧列"}, {"旧数据", "保留"}}
	for i, row := range before {
		addr, err := excelize.JoinCellName("A", i+1)
		if err != nil {
			t.Fatal(err)
		}
		cells := append([]string(nil), row...)
		if err := wb.File().SetSheetRow("Sheet1", addr, &cells); err != nil {
			t.Fatal(err)
		}
	}

	return wb, before
}

func prbRowsEqual(t *testing.T, wb *excelizex.Workbook, sheet string, want [][]string) {
	t.Helper()
	rows, err := wb.File().GetRows(sheet)
	if err != nil {
		t.Fatalf("GetRows(%q): %v", sheet, err)
	}
	if fmt.Sprint(rows) != fmt.Sprint(want) {
		t.Fatalf("%s rows = %q, want %q", sheet, rows, want)
	}
}

type prbNoticeAfterHeaderLayout struct {
	layout.HeaderData
}

func (prbNoticeAfterHeaderLayout) NoticeRow() (int, bool) { return 3, true }

type prbDataBeforeHeaderLayout struct {
	layout.HeaderData
}

func (prbDataBeforeHeaderLayout) DataStartRow() int { return 1 }

// prbFlakyDataStartLayout returns a valid data row during planning, then a row
// that collides with the streamed header row during applyStream. This forces a
// failure after NewStreamWriter has already been called.
type prbFlakyDataStartLayout struct {
	layout.HeaderData
	calls int
}

func (l *prbFlakyDataStartLayout) DataStartRow() int {
	l.calls++
	if l.calls <= 2 {
		return 2
	}

	return 1
}

type prbWideHeaderLayout struct {
	layout.HeaderData
}

func (prbWideHeaderLayout) RenderHeaders([]string) ([][]any, error) {
	return [][]any{make([]any, excelize.MaxColumns+1)}, nil
}

type prbMergeRowLayout struct {
	layout.HeaderData
}

func (prbMergeRowLayout) HeaderMerges(int, int) []layout.Merge {
	return []layout.Merge{{Row: 2, From: 0, To: 1}}
}

type prbMergeReverseLayout struct {
	layout.HeaderData
}

func (prbMergeReverseLayout) HeaderMerges(int, int) []layout.Merge {
	return []layout.Merge{{Row: 1, From: 1, To: 0}}
}

type prbMergeOutOfRangeLayout struct {
	layout.HeaderData
}

func (prbMergeOutOfRangeLayout) HeaderMerges(int, int) []layout.Merge {
	return []layout.Merge{{Row: 1, From: 0, To: 2}}
}

func TestStreamFailureLeavesSaveableWorkbook(t *testing.T) {
	t.Run("dropdown options over column limit", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if _, err := wb.File().NewSheet("S"); err != nil {
			t.Fatal(err)
		}
		if err := wb.File().SetCellStr("S", "A1", "原值"); err != nil {
			t.Fatal(err)
		}
		opts := make([]string, excelize.MaxColumns+1)
		for i := range opts {
			opts[i] = fmt.Sprintf("o%d", i)
		}
		err := excelizex.Write[simpleRow](wb.Sheet("S").WithLayout(layout.HeaderData{})).
			Dropdown("姓名", opts).
			Stream(func(yield func(simpleRow) error) error {
				return yield(simpleRow{Name: "新值", Age: 1})
			}).Apply()
		if err == nil || !strings.Contains(err.Error(), "column limit") {
			t.Fatalf("err = %v, want column limit error", err)
		}
		out := prbSaveAndReopen(t, wb)
		prbRowsEqual(t, out, "S", [][]string{{"原值"}})
		if mustSheetExists(t, out, "S_opts") {
			t.Fatal("options sheet created despite prevalidation failure")
		}
	})

	t.Run("invalid layout row order", func(t *testing.T) {
		wb, before := prbSeedOldSheet(t)
		err := excelizex.Write[simpleRow](wb.Sheet("Sheet1").WithLayout(prbNoticeAfterHeaderLayout{})).
			Stream(func(yield func(simpleRow) error) error {
				return yield(simpleRow{Name: "新值", Age: 1})
			}).Apply()
		if err == nil || !strings.Contains(err.Error(), "notice row") {
			t.Fatalf("err = %v, want notice row error", err)
		}
		out := prbSaveAndReopen(t, wb)
		prbRowsEqual(t, out, "Sheet1", before)
	})

	t.Run("stream SetRow failure after writer creation", func(t *testing.T) {
		wb, _ := prbSeedOldSheet(t)
		flaky := &prbFlakyDataStartLayout{}
		err := excelizex.Write[simpleRow](wb.Sheet("Sheet1").WithLayout(flaky)).
			Stream(func(yield func(simpleRow) error) error {
				return yield(simpleRow{Name: "新值", Age: 1})
			}).Apply()
		if err == nil || !strings.Contains(err.Error(), "already been written") {
			t.Fatalf("err = %v, want stream row order error", err)
		}
		out := prbSaveAndReopen(t, wb)
		if _, err := out.File().GetRows("Sheet1"); err != nil {
			t.Fatalf("GetRows after failure: %v", err)
		}
		// The failed stream must not override later normal writes on save/reopen.
		if err := excelizex.Write[simpleRow](out.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Rows(simpleRow{Name: "恢复", Age: 9}).Apply(); err != nil {
			t.Fatal(err)
		}
		after := prbSaveAndReopen(t, out)
		prbRowsEqual(t, after, "Sheet1", [][]string{{"姓名", "年龄"}, {"恢复", "9"}})
	})
}

func TestFormulaEscapesSheetNameXML(t *testing.T) {
	for _, sheet := range []string{"A&B", "A<B", "A>B", "O'Brien"} {
		sheet := sheet
		t.Run("dropdown "+sheet, func(t *testing.T) {
			wb := excelizex.New()
			t.Cleanup(func() { _ = wb.Close() })
			if err := excelizex.Write[simpleRow](wb.Sheet(sheet).WithLayout(layout.HeaderData{})).
				Dropdown("姓名", []string{"甲", "乙"}).
				Template().Apply(); err != nil {
				t.Fatal(err)
			}
			out := prbSaveAndReopen(t, wb)
			dvs, err := out.File().GetDataValidations(sheet)
			if err != nil {
				t.Fatalf("GetDataValidations: %v", err)
			}
			if len(dvs) != 1 {
				t.Fatalf("validations = %d, want 1", len(dvs))
			}
			want := fmt.Sprintf("'%s_opts'!$A$1:$B$1", strings.ReplaceAll(sheet, "'", "''"))
			if dvs[0].Formula1 != want {
				t.Fatalf("Formula1 = %q, want %q", dvs[0].Formula1, want)
			}
		})
		t.Run("cascade "+sheet, func(t *testing.T) {
			wb := excelizex.New()
			t.Cleanup(func() { _ = wb.Close() })
			if err := excelizex.Write[regionRow](wb.Sheet(sheet).WithLayout(layout.HeaderData{})).
				Cascade("市", "省", map[string][]string{"浙江": {"杭州", "宁波"}}).
				Template().Apply(); err != nil {
				t.Fatal(err)
			}
			out := prbSaveAndReopen(t, wb)
			dvs, err := out.File().GetDataValidations(sheet)
			if err != nil {
				t.Fatalf("GetDataValidations: %v", err)
			}
			if len(dvs) != 2 {
				t.Fatalf("validations = %d, want 2", len(dvs))
			}
			foundParent, foundChild := false, false
			wantParent := fmt.Sprintf("'%s_opts'!$A$1:$A$1", strings.ReplaceAll(sheet, "'", "''"))
			var gotFormulas []string
			for _, dv := range dvs {
				gotFormulas = append(gotFormulas, dv.Formula1)
				if dv.Formula1 == wantParent {
					foundParent = true
				}
				if dv.Formula1 == `INDIRECT("excelizex_c1_"&$B2)` {
					foundChild = true
				}
			}
			if !foundParent || !foundChild {
				t.Fatalf("formulas = %q, want parent %q and child INDIRECT", gotFormulas, wantParent)
			}
			names := out.File().GetDefinedName()
			if len(names) != 1 {
				t.Fatalf("defined names = %+v, want 1", names)
			}
			wantRef := fmt.Sprintf("'%s_tree'!$A$1:$A$2", strings.ReplaceAll(sheet, "'", "''"))
			if names[0].RefersTo != wantRef {
				t.Fatalf("defined name RefersTo = %q, want %q", names[0].RefersTo, wantRef)
			}
		})
		t.Run("stream dropdown "+sheet, func(t *testing.T) {
			wb := excelizex.New()
			t.Cleanup(func() { _ = wb.Close() })
			if err := excelizex.Write[simpleRow](wb.Sheet(sheet).WithLayout(layout.HeaderData{})).
				Dropdown("姓名", []string{"甲", "乙"}).
				Stream(func(yield func(simpleRow) error) error {
					return yield(simpleRow{Name: "甲", Age: 1})
				}).Apply(); err != nil {
				t.Fatal(err)
			}
			out := prbSaveAndReopen(t, wb)
			if got := mustCell(t, out, sheet, "A2"); got != "甲" {
				t.Fatalf("A2 = %q", got)
			}
			dvs, err := out.File().GetDataValidations(sheet)
			if err != nil {
				t.Fatalf("GetDataValidations: %v", err)
			}
			want := fmt.Sprintf("'%s_opts'!$A$1:$B$1", strings.ReplaceAll(sheet, "'", "''"))
			if len(dvs) != 1 || dvs[0].Formula1 != want {
				t.Fatalf("validations = %+v, want %q", dvs, want)
			}
		})
	}
}

func TestStreamThenNormalWritesSurviveReopen(t *testing.T) {
	t.Run("normal Apply after stream", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := excelizex.Write[simpleRow](wb.Sheet("S").WithLayout(layout.HeaderData{})).
			Stream(func(yield func(simpleRow) error) error {
				return yield(simpleRow{Name: "流1", Age: 1})
			}).Apply(); err != nil {
			t.Fatal(err)
		}
		if err := excelizex.Write[simpleRow](wb.Sheet("S").WithLayout(layout.HeaderData{})).
			Rows(simpleRow{Name: "普通2", Age: 2}).Apply(); err != nil {
			t.Fatal(err)
		}
		prbRowsEqual(t, wb, "S", [][]string{{"姓名", "年龄"}, {"普通2", "2"}})
		out := prbSaveAndReopen(t, wb)
		prbRowsEqual(t, out, "S", [][]string{{"姓名", "年龄"}, {"普通2", "2"}})
	})

	t.Run("second stream after stream", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		for i := 0; i < 2; i++ {
			name := fmt.Sprintf("流%d", i+1)
			if err := excelizex.Write[simpleRow](wb.Sheet("S").WithLayout(layout.HeaderData{})).
				Stream(func(yield func(simpleRow) error) error {
					return yield(simpleRow{Name: name, Age: i + 1})
				}).Apply(); err != nil {
				t.Fatal(err)
			}
		}
		out := prbSaveAndReopen(t, wb)
		prbRowsEqual(t, out, "S", [][]string{{"姓名", "年龄"}, {"流2", "2"}})
	})

	t.Run("WriteErrors after stream", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		sheet := wb.Sheet("S").WithLayout(layout.HeaderData{})
		if err := excelizex.Write[prbStreamErrRow](sheet).
			Stream(func(yield func(prbStreamErrRow) error) error {
				if err := yield(prbStreamErrRow{Name: "甲", Age: 18}); err != nil {
					return err
				}
				if err := yield(prbStreamErrRow{Name: "", Age: 20}); err != nil {
					return err
				}
				return yield(prbStreamErrRow{Name: "丙", Age: 30})
			}).Apply(); err != nil {
			t.Fatal(err)
		}
		_, res, err := excelizex.Read[prbStreamErrRow](sheet).
			Validate(prbNameValidator{}).
			Collect(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if !res.HasErrors() {
			t.Fatal("expected validation error for empty name")
		}
		if err := wb.WriteErrors(res); err != nil {
			t.Fatal(err)
		}
		rows, err := wb.File().GetRows("S")
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 2 || rows[0][2] != "错误原因" || rows[1][1] != "20" || rows[1][2] == "" {
			t.Fatalf("rows after WriteErrors = %q", rows)
		}
		out := prbSaveAndReopen(t, wb)
		reloaded, err := out.File().GetRows("S")
		if err != nil {
			t.Fatal(err)
		}
		if len(reloaded) != 2 || reloaded[0][2] != "错误原因" || reloaded[1][1] != "20" || reloaded[1][2] == "" {
			t.Fatalf("reloaded rows after WriteErrors = %q", reloaded)
		}
	})
}

type prbStreamErrRow struct {
	Name string `excel:"姓名"`
	Age  int    `excel:"年龄"`
}

type prbNameValidator struct{}

func (prbNameValidator) Validate(row any) error {
	r, ok := row.(*prbStreamErrRow)
	if !ok {
		return errors.New("unexpected row type")
	}
	if r.Name == "" {
		return errors.New("姓名不能为空")
	}

	return nil
}

type prbLargeStreamRow struct {
	Name string `excel:"姓名"`
	Data string `excel:"数据"`
}

func TestRepeatedLargeStreamApplyReleasesTempFiles(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)

	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	payload := strings.Repeat("x", excelize.StreamChunkSize+1024*1024)
	checkNoTemp := func(step string) {
		t.Helper()
		leftovers, err := filepath.Glob(filepath.Join(dir, "excelize-*"))
		if err != nil {
			t.Fatal(err)
		}
		if len(leftovers) != 0 {
			t.Fatalf("%s: leaked excelize temp files: %v", step, leftovers)
		}
		spools, err := filepath.Glob(filepath.Join(dir, "excelizex-stream-*"))
		if err != nil {
			t.Fatal(err)
		}
		if len(spools) != 0 {
			t.Fatalf("%s: leaked spool temp files: %v", step, spools)
		}
	}
	for i := 0; i < 2; i++ {
		err := excelizex.Write[prbLargeStreamRow](wb.Sheet("S").WithLayout(layout.HeaderData{})).
			Stream(func(yield func(prbLargeStreamRow) error) error {
				return yield(prbLargeStreamRow{Name: fmt.Sprintf("r%d", i), Data: payload})
			}).Apply()
		if err != nil {
			t.Fatalf("apply %d: %v", i, err)
		}
		checkNoTemp(fmt.Sprintf("after apply %d", i))
	}
	if err := wb.Close(); err != nil {
		t.Fatal(err)
	}
	checkNoTemp("after close")
}

func TestWriteApplyNilGuards(t *testing.T) {
	var nilBuilder *excelizex.WriteBuilder[simpleRow]
	if err := nilBuilder.Apply(); err == nil || !strings.Contains(err.Error(), "nil write builder") {
		t.Fatalf("nil builder Apply err = %v", err)
	}
	sourceCalled := false
	err := excelizex.Write[simpleRow](nil).
		Stream(func(yield func(simpleRow) error) error {
			sourceCalled = true
			return yield(simpleRow{Name: "x", Age: 1})
		}).Apply()
	if err == nil || !strings.Contains(err.Error(), "nil sheet") {
		t.Fatalf("nil sheet Apply err = %v", err)
	}
	if sourceCalled {
		t.Fatal("stream source called for nil sheet")
	}
	if err := excelizex.Write[simpleRow](nil).Rows(simpleRow{Name: "x", Age: 1}).Apply(); err == nil ||
		!strings.Contains(err.Error(), "nil sheet") {
		t.Fatalf("nil sheet Rows Apply err = %v", err)
	}
}

func TestWritePrevalidationPreservesOriginalSheet(t *testing.T) {
	hugeSchema := schema.Schema{Columns: make([]schema.Column, excelize.MaxColumns+1)}
	for i := range hugeSchema.Columns {
		hugeSchema.Columns[i] = schema.Column{
			Header:    fmt.Sprintf("列%d", i),
			FieldPath: fmt.Sprintf("F%d", i),
		}
	}
	hugeTree := make(map[string][]string, excelize.MaxColumns+1)
	for i := 0; i <= excelize.MaxColumns; i++ {
		hugeTree[fmt.Sprintf("K_%d", i)] = []string{"子"}
	}
	hugeChildren := make(map[string][]string, 1)
	hugeChildren["浙江"] = make([]string, excelize.TotalRows+1)

	cases := []struct {
		name      string
		run       func(wb *excelizex.Workbook) error
		wantError string
	}{
		{
			name: "schema columns over limit",
			run: func(wb *excelizex.Workbook) error {
				return excelizex.Write[simpleRow](wb.Sheet("Sheet1").
					WithLayout(layout.HeaderData{}).
					WithSchema(hugeSchema)).
					Template().Apply()
			},
			wantError: "column limit",
		},
		{
			name: "stream schema columns over limit before source",
			run: func(wb *excelizex.Workbook) error {
				called := false
				err := excelizex.Write[simpleRow](wb.Sheet("Sheet1").
					WithLayout(layout.HeaderData{}).
					WithSchema(hugeSchema)).
					Stream(func(yield func(simpleRow) error) error {
						called = true
						return yield(simpleRow{Name: "新值", Age: 1})
					}).Apply()
				if called {
					return errors.New("stream source called before column validation")
				}
				return err
			},
			wantError: "column limit",
		},
		{
			name: "dropdown options over limit",
			run: func(wb *excelizex.Workbook) error {
				opts := make([]string, excelize.MaxColumns+1)
				return excelizex.Write[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
					Dropdown("姓名", opts).Template().Apply()
			},
			wantError: "column limit",
		},
		{
			name: "cascade tree columns over limit",
			run: func(wb *excelizex.Workbook) error {
				return excelizex.Write[regionRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
					Cascade("市", "省", hugeTree).Template().Apply()
			},
			wantError: "tree columns",
		},
		{
			name: "cascade child options over row limit",
			run: func(wb *excelizex.Workbook) error {
				return excelizex.Write[regionRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
					Cascade("市", "省", hugeChildren).Template().Apply()
			},
			wantError: "row limit",
		},
		{
			name: "notice row after header",
			run: func(wb *excelizex.Workbook) error {
				return excelizex.Write[simpleRow](wb.Sheet("Sheet1").WithLayout(prbNoticeAfterHeaderLayout{})).
					Rows(simpleRow{Name: "新值", Age: 1}).Apply()
			},
			wantError: "notice row",
		},
		{
			name: "data start before header end",
			run: func(wb *excelizex.Workbook) error {
				return excelizex.Write[simpleRow](wb.Sheet("Sheet1").WithLayout(prbDataBeforeHeaderLayout{})).
					Rows(simpleRow{Name: "新值", Age: 1}).Apply()
			},
			wantError: "data start row",
		},
		{
			name: "rendered header row over column limit",
			run: func(wb *excelizex.Workbook) error {
				return excelizex.Write[simpleRow](wb.Sheet("Sheet1").WithLayout(prbWideHeaderLayout{})).
					Rows(simpleRow{Name: "新值", Age: 1}).Apply()
			},
			wantError: "column limit",
		},
		{
			name: "merge row outside header band",
			run: func(wb *excelizex.Workbook) error {
				return excelizex.Write[simpleRow](wb.Sheet("Sheet1").WithLayout(prbMergeRowLayout{})).
					Rows(simpleRow{Name: "新值", Age: 1}).Apply()
			},
			wantError: "merge row",
		},
		{
			name: "merge reversed columns",
			run: func(wb *excelizex.Workbook) error {
				return excelizex.Write[simpleRow](wb.Sheet("Sheet1").WithLayout(prbMergeReverseLayout{})).
					Rows(simpleRow{Name: "新值", Age: 1}).Apply()
			},
			wantError: "merge columns",
		},
		{
			name: "merge columns beyond headers",
			run: func(wb *excelizex.Workbook) error {
				return excelizex.Write[simpleRow](wb.Sheet("Sheet1").WithLayout(prbMergeOutOfRangeLayout{})).
					Rows(simpleRow{Name: "新值", Age: 1}).Apply()
			},
			wantError: "merge columns",
		},
		{
			name: "explicit schema header whitespace",
			run: func(wb *excelizex.Workbook) error {
				sc := schema.Schema{Columns: []schema.Column{
					{Header: " 姓名", FieldPath: "Name"},
					{Header: "年龄", FieldPath: "Age"},
				}}
				return excelizex.Write[simpleRow](wb.Sheet("Sheet1").
					WithLayout(layout.HeaderData{}).
					WithSchema(sc)).
					Rows(simpleRow{Name: "新值", Age: 1}).Apply()
			},
			wantError: "whitespace",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wb, before := prbSeedOldSheet(t)
			err := tc.run(wb)
			if err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("err = %v, want %q", err, tc.wantError)
			}
			rows, rowsErr := wb.File().GetRows("Sheet1")
			if rowsErr != nil {
				t.Fatal(rowsErr)
			}
			if fmt.Sprint(rows) != fmt.Sprint(before) {
				t.Fatalf("sheet mutated on prevalidation error: %q want %q", rows, before)
			}
			out := prbSaveAndReopen(t, wb)
			prbRowsEqual(t, out, "Sheet1", before)
		})
	}
}
