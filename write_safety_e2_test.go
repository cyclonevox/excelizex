package excelizex_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	excelizex "github.com/cyclonevox/excelizex"
	"github.com/cyclonevox/excelizex/layout"
	"github.com/cyclonevox/excelizex/schema"
	"github.com/xuri/excelize/v2"
)

type e2BadHeaderStyleRow struct {
	Name string `excel:"姓名" style:"nope,body"`
}

type e2BadBodyStyleRow struct {
	Age int `excel:"年龄" style:"header,nope"`
}

type e2RenderErrorLayout struct {
	layout.HeaderData
}

func (e2RenderErrorLayout) RenderHeaders([]string) ([][]any, error) {
	return nil, errors.New("render boom")
}

type e2WrongHeaderCountLayout struct {
	layout.HeaderData
}

func (e2WrongHeaderCountLayout) RenderHeaders([]string) ([][]any, error) {
	return nil, nil
}

type e2BadHeaderBoundsLayout struct {
	layout.HeaderData
}

func (e2BadHeaderBoundsLayout) HeaderRows() (int, int) {
	return 0, 0
}

type e2BadMergeLayout struct {
	layout.HeaderData
}

func (e2BadMergeLayout) HeaderMerges(int, int) []layout.Merge {
	return []layout.Merge{{Row: 1, From: 0, To: -2}}
}

func TestApplyPrevalidatesStylesAndLayoutsBeforeMutation(t *testing.T) {
	cases := []struct {
		name      string
		run       func(wb *excelizex.Workbook) error
		wantError string
	}{
		{
			name: "unknown header style rows",
			run: func(wb *excelizex.Workbook) error {
				return excelizex.Write[e2BadHeaderStyleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
					Rows(e2BadHeaderStyleRow{Name: "新值"}).Apply()
			},
			wantError: "unknown",
		},
		{
			name: "unknown body style rows",
			run: func(wb *excelizex.Workbook) error {
				return excelizex.Write[e2BadBodyStyleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
					Rows(e2BadBodyStyleRow{Age: 18}).Apply()
			},
			wantError: "unknown",
		},
		{
			name: "unknown style template",
			run: func(wb *excelizex.Workbook) error {
				return excelizex.Write[e2BadHeaderStyleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
					Template().Apply()
			},
			wantError: "unknown",
		},
		{
			name: "unknown header style stream",
			run: func(wb *excelizex.Workbook) error {
				called := false
				err := excelizex.Write[e2BadHeaderStyleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
					Stream(func(yield func(e2BadHeaderStyleRow) error) error {
						called = true
						return yield(e2BadHeaderStyleRow{Name: "新值"})
					}).Apply()
				if !called && err != nil && strings.Contains(err.Error(), "unknown") {
					return err
				}
				if called {
					return errors.New("stream source called before style validation")
				}
				return err
			},
			wantError: "unknown",
		},
		{
			name: "layout render error",
			run: func(wb *excelizex.Workbook) error {
				return excelizex.Write[e2BadHeaderStyleRow](wb.Sheet("Sheet1").WithLayout(e2RenderErrorLayout{})).
					Template().Apply()
			},
			wantError: "render boom",
		},
		{
			name: "layout wrong header count",
			run: func(wb *excelizex.Workbook) error {
				return excelizex.Write[e2BadHeaderStyleRow](wb.Sheet("Sheet1").WithLayout(e2WrongHeaderCountLayout{})).
					Template().Apply()
			},
			wantError: "header rows",
		},
		{
			name: "layout invalid header bounds",
			run: func(wb *excelizex.Workbook) error {
				return excelizex.Write[e2BadHeaderStyleRow](wb.Sheet("Sheet1").WithLayout(e2BadHeaderBoundsLayout{})).
					Template().Apply()
			},
			wantError: "header rows",
		},
		{
			name: "layout invalid merge",
			run: func(wb *excelizex.Workbook) error {
				return excelizex.Write[e2BadHeaderStyleRow](wb.Sheet("Sheet1").WithLayout(e2BadMergeLayout{})).
					Template().Apply()
			},
			wantError: "merge",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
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
			err := tc.run(wb)
			if err == nil {
				t.Fatal("expected error")
			}
			if tc.wantError != "" && !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("error %q does not contain %q", err, tc.wantError)
			}
			rows, err := wb.File().GetRows("Sheet1")
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(rows, before) {
				t.Fatalf("sheet mutated on prevalidation error: got %q want %q", rows, before)
			}
		})
	}
}

func TestWithSchemaRejectsInvalidSchemaBeforeMutation(t *testing.T) {
	seed := func(t *testing.T) (*excelizex.Workbook, [][]string) {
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
	duplicate := schema.Schema{Columns: []schema.Column{
		{Header: "姓名", FieldPath: "Name"},
		{Header: "姓名", FieldPath: "Age"},
	}}
	cases := []struct {
		name      string
		schema    schema.Schema
		run       func(wb *excelizex.Workbook, sc schema.Schema) error
		wantError string
	}{
		{
			name:   "duplicate header rows",
			schema: duplicate,
			run: func(wb *excelizex.Workbook, sc schema.Schema) error {
				return excelizex.Write[simpleRow](wb.Sheet("Sheet1").
					WithLayout(layout.HeaderData{}).
					WithSchema(sc)).
					Rows(simpleRow{Name: "新值", Age: 1}).Apply()
			},
			wantError: "duplicate header",
		},
		{
			name:   "duplicate header stream",
			schema: duplicate,
			run: func(wb *excelizex.Workbook, sc schema.Schema) error {
				return excelizex.Write[simpleRow](wb.Sheet("Sheet1").
					WithLayout(layout.HeaderData{}).
					WithSchema(sc)).
					Stream(func(yield func(simpleRow) error) error {
						return yield(simpleRow{Name: "新值", Age: 1})
					}).Apply()
			},
			wantError: "duplicate header",
		},
		{
			name: "empty header rows",
			schema: schema.Schema{Columns: []schema.Column{
				{Header: "姓名", FieldPath: "Name"},
				{Header: "", FieldPath: "Age"},
			}},
			run: func(wb *excelizex.Workbook, sc schema.Schema) error {
				return excelizex.Write[simpleRow](wb.Sheet("Sheet1").
					WithLayout(layout.HeaderData{}).
					WithSchema(sc)).
					Rows(simpleRow{Name: "新值", Age: 1}).Apply()
			},
			wantError: "empty column header",
		},
		{
			name:   "no columns template",
			schema: schema.Schema{},
			run: func(wb *excelizex.Workbook, sc schema.Schema) error {
				return excelizex.Write[simpleRow](wb.Sheet("Sheet1").
					WithLayout(layout.HeaderData{}).
					WithSchema(sc)).
					Template().Apply()
			},
			wantError: "no columns",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wb, before := seed(t)
			err := tc.run(wb, tc.schema)
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("error %q does not contain %q", err, tc.wantError)
			}
			rows, err := wb.File().GetRows("Sheet1")
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(rows, before) {
				t.Fatalf("sheet mutated on invalid schema: got %q want %q", rows, before)
			}
		})
	}
}

func TestStreamFailurePreservesOriginalSheet(t *testing.T) {
	seed := func(t *testing.T) (*excelizex.Workbook, [][]string) {
		t.Helper()
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := excelizex.Write[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Rows(simpleRow{Name: "原甲", Age: 1}, simpleRow{Name: "原乙", Age: 2}).Apply(); err != nil {
			t.Fatal(err)
		}
		rows, err := wb.File().GetRows("Sheet1")
		if err != nil {
			t.Fatal(err)
		}
		return wb, rows
	}
	assertPreserved := func(t *testing.T, wb *excelizex.Workbook, want [][]string) {
		t.Helper()
		rows, err := wb.File().GetRows("Sheet1")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(rows, want) {
			t.Fatalf("sheet mutated on stream error: got %q want %q", rows, want)
		}
		n := reloadWorkbook(t, wb)
		reloaded, err := n.File().GetRows("Sheet1")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(reloaded, want) {
			t.Fatalf("reloaded sheet mutated on stream error: got %q want %q", reloaded, want)
		}
	}

	t.Run("source errors before second row", func(t *testing.T) {
		wb, before := seed(t)
		sentinel := errors.New("source failed on row 2")
		err := excelizex.Write[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Stream(func(yield func(simpleRow) error) error {
				if err := yield(simpleRow{Name: "新甲", Age: 10}); err != nil {
					return err
				}
				return sentinel
			}).Apply()
		if !errors.Is(err, sentinel) {
			t.Fatalf("error=%v want sentinel", err)
		}
		assertPreserved(t, wb, before)
	})

	t.Run("second row export errors", func(t *testing.T) {
		wb, before := seed(t)
		err := excelizex.Write[StudentRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Stream(func(yield func(StudentRow) error) error {
				if err := yield(StudentRow{Name: "新甲", Age: 10, Grade: 1}); err != nil {
					return err
				}
				return yield(StudentRow{Name: "新乙", Age: 11, Grade: 99})
			}).Apply()
		if err == nil || !strings.Contains(err.Error(), "unknown grade") {
			t.Fatalf("error=%v want export error on row 2", err)
		}
		assertPreserved(t, wb, before)
	})

	t.Run("new target sheet not created", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		sentinel := errors.New("source failed")
		err := excelizex.Write[simpleRow](wb.Sheet("新表").WithLayout(layout.HeaderData{})).
			Stream(func(yield func(simpleRow) error) error {
				if err := yield(simpleRow{Name: "新甲", Age: 10}); err != nil {
					return err
				}
				return sentinel
			}).Apply()
		if !errors.Is(err, sentinel) {
			t.Fatalf("error=%v want sentinel", err)
		}
		idx, err := wb.File().GetSheetIndex("新表")
		if err != nil {
			t.Fatal(err)
		}
		if idx != -1 {
			t.Fatal("target sheet created on failed stream write")
		}
	})
}

type e2StyledErrorRow struct {
	Name string `excel:"姓名" style:"header,body-blue"`
	Age  int    `excel:"年龄" style:"header,body"`
}

func TestWriteErrorsPreservesFailedRowStyles(t *testing.T) {
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	if err := excelizex.Write[e2StyledErrorRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Rows(
			e2StyledErrorRow{Name: "甲", Age: 18},
			e2StyledErrorRow{Name: "乙", Age: 20},
			e2StyledErrorRow{Name: "丙", Age: 30},
			e2StyledErrorRow{Name: "丁", Age: 40},
		).Apply(); err != nil {
		t.Fatal(err)
	}
	numFmtID, err := wb.File().NewStyle(&excelize.Style{NumFmt: 4})
	if err != nil {
		t.Fatal(err)
	}
	boldID, err := wb.File().NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		t.Fatal(err)
	}
	if err := wb.File().SetCellStr("Sheet1", "B3", "bad"); err != nil {
		t.Fatal(err)
	}
	if err := wb.File().SetCellStyle("Sheet1", "B3", "B3", numFmtID); err != nil {
		t.Fatal(err)
	}
	if err := wb.File().SetCellStr("Sheet1", "B5", "worse"); err != nil {
		t.Fatal(err)
	}
	if err := wb.File().SetCellStyle("Sheet1", "A5", "A5", boldID); err != nil {
		t.Fatal(err)
	}
	styles := func(addrs ...string) map[string]int {
		t.Helper()
		out := make(map[string]int, len(addrs))
		for _, addr := range addrs {
			id, err := wb.File().GetCellStyle("Sheet1", addr)
			if err != nil {
				t.Fatal(err)
			}
			out[addr] = id
		}
		return out
	}
	before := styles("A3", "B3", "A5", "B5")
	if before["A3"] == 0 || before["B3"] != numFmtID || before["A5"] != boldID || before["B5"] == 0 {
		t.Fatalf("unexpected setup styles: %v (numFmt=%d bold=%d)", before, numFmtID, boldID)
	}

	_, res, err := excelizex.Read[e2StyledErrorRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	errs := res.Errors()
	if len(errs) != 2 || errs[0].Row != 3 || errs[1].Row != 5 {
		t.Fatalf("errors=%+v want rows 3 and 5", errs)
	}
	if err := wb.WriteErrors(res); err != nil {
		t.Fatal(err)
	}
	rows, err := wb.File().GetRows("Sheet1")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[1][0] != "乙" || rows[1][1] != "bad" || rows[2][0] != "丁" || rows[2][1] != "worse" {
		t.Fatalf("rewritten rows=%q", rows)
	}
	after := styles("A2", "B2", "A3", "B3")
	if after["A2"] != before["A3"] || after["B2"] != before["B3"] ||
		after["A3"] != before["A5"] || after["B3"] != before["B5"] {
		t.Fatalf("styles not preserved: before=%v after=%v", before, after)
	}

	n := reloadWorkbook(t, wb)
	reloadedID, err := n.File().GetCellStyle("Sheet1", "B2")
	if err != nil {
		t.Fatal(err)
	}
	reloadedStyle, err := n.File().GetStyle(reloadedID)
	if err != nil {
		t.Fatal(err)
	}
	if reloadedStyle.NumFmt != 4 {
		t.Fatalf("reloaded B2 NumFmt=%d want 4", reloadedStyle.NumFmt)
	}
}
