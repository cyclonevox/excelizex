package excelizex_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	excelizex "github.com/cyclonevox/excelizex"
	"github.com/cyclonevox/excelizex/layout"
	"github.com/cyclonevox/excelizex/schema"
)

type typedNilValidator struct {
	calls *int
}

func (v *typedNilValidator) Validate(any) error {
	if v == nil {
		panic("typed-nil validator invoked")
	}
	(*v.calls)++

	return nil
}

func TestValidateFiltersTypedNilValidator(t *testing.T) {
	calls := 0
	var typedNil *typedNilValidator
	wb := newNilGuardSheet(t)
	rows, res, err := excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Validate(typedNil, &typedNilValidator{calls: &calls}).
		Collect(context.Background())
	if err != nil || res.HasErrors() || len(rows) != 1 || rows[0].Name != "张三" || calls != 1 {
		t.Fatalf("rows=%+v errors=%v err=%v calls=%d", rows, res.Errors(), err, calls)
	}

	eachCalls := 0
	res, err = excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Validate(typedNil, &typedNilValidator{calls: &eachCalls}).
		Each(context.Background(), func(excelizex.Context, simpleRow) error { return nil })
	if err != nil || res.HasErrors() || eachCalls != 1 {
		t.Fatalf("errors=%v err=%v calls=%d", res.Errors(), err, eachCalls)
	}
}

type badDataStartLayout struct {
	layout.HeaderData
	start int
}

func (l badDataStartLayout) DataStartRow() int { return l.start }

func TestBadDataStartRowLayoutRejected(t *testing.T) {
	for _, start := range []int{0, -1} {
		t.Run(fmt.Sprintf("start=%d", start), func(t *testing.T) {
			wb := newNilGuardSheet(t)
			lyt := badDataStartLayout{start: start}

			if _, _, err := excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(lyt)).
				Collect(context.Background()); err == nil || !strings.Contains(err.Error(), "data start row") {
				t.Fatalf("Collect err=%v", err)
			}

			called := false
			if _, err := excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(lyt)).
				Each(context.Background(), func(excelizex.Context, simpleRow) error {
					called = true
					return nil
				}); err == nil || !strings.Contains(err.Error(), "data start row") {
				t.Fatalf("Each err=%v", err)
			}
			if called {
				t.Fatal("callback ran for invalid layout")
			}
		})
	}
}

func TestWithSchemaDeepCopyAndValidationConsistency(t *testing.T) {
	wb := newNilGuardSheet(t)

	sc := schema.Schema{Columns: []schema.Column{
		{Header: "姓名", FieldPath: "Name", Style: []string{"body"}},
		{Header: "年龄", FieldPath: "Age"},
	}}
	sheet := wb.Sheet("Sheet1").WithLayout(layout.HeaderData{}).WithSchema(sc)
	sc.Columns[0].Header = "被调用方改写"
	sc.Columns[0].Style[0] = "changed"
	sc.Columns = append(sc.Columns, schema.Column{Header: "多余", FieldPath: "Extra"})

	rows, res, err := excelizex.Read[simpleRow](sheet).Collect(context.Background())
	if err != nil || res.HasErrors() || len(rows) != 1 || rows[0].Name != "张三" || rows[0].Age != 18 {
		t.Fatalf("rows=%+v errors=%v err=%v", rows, res.Errors(), err)
	}

	invalid := schema.Schema{Columns: []schema.Column{
		{Header: "姓名", FieldPath: "Name"},
		{Header: "姓名", FieldPath: "Age"},
	}}
	badSheet := wb.Sheet("Sheet1").WithLayout(layout.HeaderData{}).WithSchema(invalid)
	// Mutating the caller's schema after WithSchema must not repair the
	// sheet's deep-copied (and still invalid) snapshot.
	invalid.Columns[1].Header = "年龄"
	if _, _, err := excelizex.Read[simpleRow](badSheet).Collect(context.Background()); err == nil ||
		!strings.Contains(err.Error(), "duplicate header") {
		t.Fatalf("expected duplicate header error from stored snapshot, got %v", err)
	}

	// Replacing the schema must not keep the previous cached validation error.
	badSheet.WithSchema(schema.Schema{Columns: []schema.Column{
		{Header: "姓名", FieldPath: "Name"},
		{Header: "年龄", FieldPath: "Age"},
	}})
	rows, res, err = excelizex.Read[simpleRow](badSheet).Collect(context.Background())
	if err != nil || res.HasErrors() || len(rows) != 1 || rows[0].Name != "张三" {
		t.Fatalf("after valid WithSchema rows=%+v errors=%v err=%v", rows, res.Errors(), err)
	}
}

func TestReadBuilderNilChainingGuards(t *testing.T) {
	var rb *excelizex.ReadBuilder[simpleRow]
	if got := rb.SetConcurrency(4); got != nil {
		t.Fatalf("SetConcurrency on nil builder returned %v", got)
	}
	if got := rb.SetFailFast(); got != nil {
		t.Fatalf("SetFailFast on nil builder returned %v", got)
	}
}
