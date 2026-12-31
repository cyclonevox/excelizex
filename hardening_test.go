package excelizex_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	excelizex "github.com/cyclonevox/excelizex"
	"github.com/cyclonevox/excelizex/layout"
	"github.com/cyclonevox/excelizex/schema"
)

type countingValidator struct {
	calls *int
}

func (v countingValidator) Validate(any) error {
	*v.calls = *v.calls + 1

	return nil
}

func newNilGuardSheet(t *testing.T) *excelizex.Workbook {
	t.Helper()
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	f := wb.File()
	if err := f.SetSheetRow("Sheet1", "A1", &[]string{"姓名", "年龄"}); err != nil {
		t.Fatal(err)
	}
	if err := f.SetSheetRow("Sheet1", "A2", &[]string{"张三", "18"}); err != nil {
		t.Fatal(err)
	}

	return wb
}

func TestNilParameterGuards(t *testing.T) {
	t.Run("Open nil reader", func(t *testing.T) {
		if _, err := excelizex.Open(nil); err == nil {
			t.Fatal("expected nil reader error")
		}
		var nilBuf *bytes.Buffer
		if _, err := excelizex.Open(nilBuf); err == nil {
			t.Fatal("expected typed nil reader error")
		}
	})

	t.Run("Save nil writer", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := wb.Save(nil); err == nil {
			t.Fatal("expected nil writer error")
		}
		var nilBuf *bytes.Buffer
		if err := wb.Save(nilBuf); err == nil {
			t.Fatal("expected typed nil writer error")
		}
	})

	t.Run("nil workbook methods", func(t *testing.T) {
		var wb *excelizex.Workbook
		if wb.File() != nil {
			t.Fatal("expected nil File")
		}
		if err := wb.Save(&bytes.Buffer{}); err == nil {
			t.Fatal("expected nil workbook Save error")
		}
		if err := wb.RegisterStyle(nil); err == nil {
			t.Fatal("expected nil workbook RegisterStyle error")
		}
	})

	t.Run("Validate ignores nil validator", func(t *testing.T) {
		wb := newNilGuardSheet(t)
		calls := 0
		rows, res, err := excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Validate(nil, countingValidator{calls: &calls}, nil).
			Collect(nil)
		if err != nil {
			t.Fatal(err)
		}
		if res.HasErrors() || len(rows) != 1 || rows[0].Name != "张三" || calls != 1 {
			t.Fatalf("rows=%+v errors=%v calls=%d", rows, res.Errors(), calls)
		}
	})

	t.Run("Collect and Each nil context", func(t *testing.T) {
		wb := newNilGuardSheet(t)
		rows, res, err := excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Collect(nil)
		if err != nil || res.HasErrors() || len(rows) != 1 || rows[0].Age != 18 {
			t.Fatalf("Collect nil ctx rows=%+v errors=%v err=%v", rows, res.Errors(), err)
		}

		seen := 0
		res, err = excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Each(nil, func(c excelizex.Context, row simpleRow) error {
				seen++
				if c.Context == nil || c.Row != 2 || row.Age != 18 {
					t.Fatalf("callback ctx=%+v row=%+v", c, row)
				}

				return nil
			})
		if err != nil || res.HasErrors() || seen != 1 {
			t.Fatalf("Each nil ctx seen=%d errors=%v err=%v", seen, res.Errors(), err)
		}
	})

	t.Run("EachMap nil context", func(t *testing.T) {
		wb := newNilGuardSheet(t)
		rb := excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{}))
		seen := 0
		res, err := excelizex.EachMap(rb, nil, func(r simpleRow) (int, error) {
			return r.Age, nil
		}, func(c excelizex.Context, age int) error {
			seen++
			if c.Context == nil || c.Row != 2 || age != 18 {
				t.Fatalf("mapped ctx=%+v age=%d", c, age)
			}

			return nil
		})
		if err != nil || res.HasErrors() || seen != 1 {
			t.Fatalf("EachMap nil ctx seen=%d errors=%v err=%v", seen, res.Errors(), err)
		}
	})

	t.Run("nil read builder and sheet", func(t *testing.T) {
		var rb *excelizex.ReadBuilder[simpleRow]
		if _, _, err := rb.Collect(nil); err == nil {
			t.Fatal("expected nil builder Collect error")
		}
		if _, err := rb.Each(nil, nil); err == nil {
			t.Fatal("expected nil builder Each error")
		}
		if _, _, err := excelizex.Read[simpleRow](nil).Collect(context.Background()); err == nil {
			t.Fatal("expected nil sheet Collect error")
		}
		if _, err := excelizex.Read[simpleRow](nil).Each(context.Background(), nil); err == nil {
			t.Fatal("expected nil sheet Each error")
		}
	})
}

func TestWithSchemaRejectsDuplicateHeaders(t *testing.T) {
	sc := schema.Schema{Columns: []schema.Column{
		{Header: "姓名", FieldPath: "Name"},
		{Header: "姓名", FieldPath: "Age"},
	}}

	t.Run("read", func(t *testing.T) {
		wb := newNilGuardSheet(t)
		_, _, err := excelizex.Read[simpleRow](wb.Sheet("Sheet1").
			WithLayout(layout.HeaderData{}).
			WithSchema(sc)).
			Collect(context.Background())
		if err == nil || !strings.Contains(err.Error(), "duplicate header") {
			t.Fatalf("expected duplicate header read error, got %v", err)
		}
	})

	t.Run("write rows", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		err := excelizex.Write[simpleRow](wb.Sheet("Sheet1").
			WithLayout(layout.HeaderData{}).
			WithSchema(sc)).
			Rows(simpleRow{Name: "甲", Age: 1}).
			Apply()
		if err == nil || !strings.Contains(err.Error(), "duplicate header") {
			t.Fatalf("expected duplicate header write error, got %v", err)
		}
	})
}

type HardeningHookBase struct {
	Grade int `excel:"等级"`
}

func (b *HardeningHookBase) ExcelGrade(raw string) error {
	switch raw {
	case "A":
		b.Grade = 1
	case "B":
		b.Grade = 2
	default:
		return nil
	}

	return nil
}

func (b *HardeningHookBase) ExcelExportGrade() (string, error) {
	switch b.Grade {
	case 1:
		return "A", nil
	case 2:
		return "B", nil
	default:
		return "", nil
	}
}

type hardeningHookRow struct {
	*HardeningHookBase
	Name string `excel:"姓名"`
}

func TestNilEmbeddedPointerHooksReadWrite(t *testing.T) {
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	if err := wb.File().SetSheetRow("Sheet1", "A1", &[]string{"姓名", "等级"}); err != nil {
		t.Fatal(err)
	}
	if err := wb.File().SetSheetRow("Sheet1", "A2", &[]string{"甲", "A"}); err != nil {
		t.Fatal(err)
	}
	rows, res, err := excelizex.Read[hardeningHookRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Collect(context.Background())
	if err != nil || res.HasErrors() || len(rows) != 1 {
		t.Fatalf("rows=%+v errors=%v err=%v", rows, res.Errors(), err)
	}
	if rows[0].HardeningHookBase == nil || rows[0].Grade != 1 || rows[0].Name != "甲" {
		t.Fatalf("row=%+v", rows[0])
	}

	wb2 := excelizex.New()
	t.Cleanup(func() { _ = wb2.Close() })
	if err := excelizex.Write[hardeningHookRow](wb2.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Rows(hardeningHookRow{Name: "乙"}).Apply(); err != nil {
		t.Fatal(err)
	}
	if got := mustCell(t, wb2, "Sheet1", "B2"); got != "乙" {
		t.Fatalf("B2=%q", got)
	}
	if got := mustCell(t, wb2, "Sheet1", "A2"); got != "" {
		t.Fatalf("nil embedded hook cell A2=%q", got)
	}

	wb3 := excelizex.New()
	t.Cleanup(func() { _ = wb3.Close() })
	if err := excelizex.Write[hardeningHookRow](wb3.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Rows(hardeningHookRow{Name: "丙", HardeningHookBase: &HardeningHookBase{Grade: 2}}).Apply(); err != nil {
		t.Fatal(err)
	}
	if got := mustCell(t, wb3, "Sheet1", "A2"); got != "B" {
		t.Fatalf("non-nil embedded hook cell A2=%q", got)
	}
}
