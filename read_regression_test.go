package excelizex_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	excelizex "github.com/cyclonevox/excelizex"
	"github.com/cyclonevox/excelizex/layout"
)

type RegLeft struct {
	Code string `excel:"左"`
}

type RegRight struct {
	Code string `excel:"右"`
}

type RegBoth struct {
	RegLeft
	RegRight
}

type RegShadow struct {
	RegLeft
	Code string `excel:"右"`
}

type RegNested struct {
	RegBoth
	Extra string `excel:"外"`
}

// Item 3: embedded fields with the same leaf name and shadowing bind independently.
func TestEmbeddedFieldBinding(t *testing.T) {
	t.Run("same-level embeds", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		v := RegBoth{RegLeft: RegLeft{Code: "L"}, RegRight: RegRight{Code: "R"}}
		if err := excelizex.Write[RegBoth](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Rows(v).Apply(); err != nil {
			t.Fatal(err)
		}
		n := reloadWorkbook(t, wb)
		rows, res, err := excelizex.Read[RegBoth](n.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Collect(context.Background())
		if err != nil || res.HasErrors() || len(rows) != 1 || rows[0] != v {
			t.Fatalf("rows=%+v errors=%v err=%v", rows, res.Errors(), err)
		}
	})
	t.Run("shadowing", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		v := RegShadow{RegLeft: RegLeft{Code: "L"}, Code: "R"}
		if err := excelizex.Write[RegShadow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Rows(v).Apply(); err != nil {
			t.Fatal(err)
		}
		n := reloadWorkbook(t, wb)
		rows, res, err := excelizex.Read[RegShadow](n.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Collect(context.Background())
		if err != nil || res.HasErrors() || len(rows) != 1 || rows[0] != v {
			t.Fatalf("rows=%+v errors=%v err=%v", rows, res.Errors(), err)
		}
	})
	t.Run("nested embeds", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		v := RegNested{
			RegBoth: RegBoth{RegLeft: RegLeft{Code: "L"}, RegRight: RegRight{Code: "R"}},
			Extra:   "X",
		}
		if err := excelizex.Write[RegNested](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Rows(v).Apply(); err != nil {
			t.Fatal(err)
		}
		n := reloadWorkbook(t, wb)
		rows, res, err := excelizex.Read[RegNested](n.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Collect(context.Background())
		if err != nil || res.HasErrors() || len(rows) != 1 || rows[0] != v {
			t.Fatalf("rows=%+v errors=%v err=%v", rows, res.Errors(), err)
		}
	})
}

type RegPtrEmbed struct {
	*RegLeft
	Name string `excel:"名"`
}

func TestAnonymousPointerEmbedImportAndExport(t *testing.T) {
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	if err := wb.File().SetSheetRow("Sheet1", "A1", &[]string{"左", "名"}); err != nil {
		t.Fatal(err)
	}
	if err := wb.File().SetSheetRow("Sheet1", "A2", &[]string{"L", "甲"}); err != nil {
		t.Fatal(err)
	}
	rows, res, err := excelizex.Read[RegPtrEmbed](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Collect(context.Background())
	if err != nil || res.HasErrors() || len(rows) != 1 || rows[0].RegLeft == nil || rows[0].RegLeft.Code != "L" {
		t.Fatalf("rows=%+v errors=%v err=%v", rows, res.Errors(), err)
	}

	wb2 := excelizex.New()
	t.Cleanup(func() { _ = wb2.Close() })
	v := RegPtrEmbed{Name: "乙"}
	if err := excelizex.Write[RegPtrEmbed](wb2.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Rows(v).Apply(); err != nil {
		t.Fatal(err)
	}
	if v.RegLeft != nil {
		t.Fatalf("export allocated nil inline pointer: %+v", v.RegLeft)
	}
	if got := mustCell(t, wb2, "Sheet1", "A2"); got != "" {
		t.Fatalf("nil inline cell A2=%q", got)
	}
}

type RegChild struct {
	City string `excel:"城市"`
}

type RegParent struct {
	Name  string    `excel:"姓名"`
	Child *RegChild `excel:",inline"`
}

// Item 4: export is read-only for nil inline pointers, including Rows and Stream.
func TestNilInlinePointerExportReadOnly(t *testing.T) {
	check := func(t *testing.T, wb *excelizex.Workbook, v *RegParent) {
		t.Helper()
		if v.Child != nil {
			t.Fatalf("export mutated DTO child: %+v", v.Child)
		}
		if got := mustCell(t, wb, "Sheet1", "B2"); got != "" {
			t.Fatalf("B2=%q", got)
		}
	}
	t.Run("rows value", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		v := RegParent{Name: "甲"}
		if err := excelizex.Write[RegParent](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Rows(v).Apply(); err != nil {
			t.Fatal(err)
		}
		check(t, wb, &v)
	})
	t.Run("rows pointer", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		v := RegParent{Name: "甲"}
		if err := excelizex.Write[*RegParent](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Rows(&v).Apply(); err != nil {
			t.Fatal(err)
		}
		check(t, wb, &v)
	})
	t.Run("stream", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		v := RegParent{Name: "甲"}
		if err := excelizex.Write[RegParent](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Stream(func(yield func(RegParent) error) error { return yield(v) }).Apply(); err != nil {
			t.Fatal(err)
		}
		check(t, wb, &v)
	})
	t.Run("dynamic columns read allocates", func(t *testing.T) {
		type row struct {
			Name  string            `excel:"姓名"`
			Child *RegChild         `excel:",inline"`
			Extra map[string]string `excel:",extend"`
		}
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		v := row{Name: "甲", Extra: map[string]string{"科目": "语文"}}
		if err := excelizex.Write[row](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Extend("科目").Rows(v).Apply(); err != nil {
			t.Fatal(err)
		}
		if v.Child != nil {
			t.Fatalf("export allocated child: %+v", v.Child)
		}
		n := reloadWorkbook(t, wb)
		got, res, err := excelizex.Read[row](n.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Collect(context.Background())
		if err != nil || res.HasErrors() || len(got) != 1 || got[0].Child == nil || got[0].Extra["科目"] != "语文" {
			t.Fatalf("rows=%+v errors=%v err=%v", got, res.Errors(), err)
		}
	})
}

type pointerText int

func (n *pointerText) MarshalText() ([]byte, error) {
	if *n == 0 {
		return nil, errors.New("zero not marshalable")
	}
	return []byte(fmt.Sprintf("N%d", *n)), nil
}

// Item 5: pointer-receiver MarshalText works on non-addressable value rows too.
func TestPointerReceiverMarshalTextWrite(t *testing.T) {
	type row struct {
		N pointerText `excel:"值"`
	}
	v := row{7}
	for _, ptr := range []bool{false, true} {
		t.Run(fmt.Sprint(ptr), func(t *testing.T) {
			wb := excelizex.New()
			t.Cleanup(func() { _ = wb.Close() })
			var err error
			if ptr {
				err = excelizex.Write[*row](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
					Rows(&v).Apply()
			} else {
				err = excelizex.Write[row](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
					Rows(v).Apply()
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := mustCell(t, wb, "Sheet1", "A2"); got != "N7" {
				t.Fatalf("A2=%q", got)
			}
		})
	}
	t.Run("error propagates before mutation", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := wb.File().SetCellStr("Sheet1", "A1", "旧内容"); err != nil {
			t.Fatal(err)
		}
		err := excelizex.Write[row](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Rows(row{0}).Apply()
		if err == nil || !strings.Contains(err.Error(), "zero not marshalable") {
			t.Fatalf("err=%v", err)
		}
		if got := mustCell(t, wb, "Sheet1", "A1"); got != "旧内容" {
			t.Fatalf("sheet mutated: A1=%q", got)
		}
	})
}

type RegExtra map[string]string

type RegExtraRow struct {
	Name  string   `excel:"名"`
	Extra RegExtra `excel:",extend"`
}

// Item 6: named string maps work for explicit, inferred, nil and round-trip paths.
func TestNamedExtendMap(t *testing.T) {
	t.Run("explicit round trip", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := excelizex.Write[RegExtraRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Extend("科目").
			Rows(RegExtraRow{Name: "甲", Extra: RegExtra{"科目": "语文"}}).Apply(); err != nil {
			t.Fatal(err)
		}
		if got := mustCell(t, wb, "Sheet1", "B2"); got != "语文" {
			t.Fatalf("B2=%q", got)
		}
		n := reloadWorkbook(t, wb)
		rows, res, err := excelizex.Read[RegExtraRow](n.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Collect(context.Background())
		if err != nil || res.HasErrors() || len(rows) != 1 || rows[0].Extra["科目"] != "语文" {
			t.Fatalf("rows=%+v errors=%v err=%v", rows, res.Errors(), err)
		}
	})
	t.Run("inferred keys", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := excelizex.Write[RegExtraRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Rows(RegExtraRow{Name: "甲", Extra: RegExtra{"数学": "90", "语文": "80"}}).Apply(); err != nil {
			t.Fatal(err)
		}
		n := reloadWorkbook(t, wb)
		rows, res, err := excelizex.Read[RegExtraRow](n.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Collect(context.Background())
		if err != nil || res.HasErrors() || len(rows) != 1 ||
			rows[0].Extra["数学"] != "90" || rows[0].Extra["语文"] != "80" {
			t.Fatalf("rows=%+v errors=%v err=%v", rows, res.Errors(), err)
		}
	})
	t.Run("nil map", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := excelizex.Write[RegExtraRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Extend("科目").
			Rows(RegExtraRow{Name: "甲", Extra: nil}).Apply(); err != nil {
			t.Fatal(err)
		}
		if got := mustCell(t, wb, "Sheet1", "B2"); got != "" {
			t.Fatalf("B2=%q", got)
		}
	})
	t.Run("stream", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := excelizex.Write[RegExtraRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Extend("科目").
			Stream(func(yield func(RegExtraRow) error) error {
				return yield(RegExtraRow{Name: "甲", Extra: RegExtra{"科目": "英语"}})
			}).Apply(); err != nil {
			t.Fatal(err)
		}
		if got := mustCell(t, wb, "Sheet1", "B2"); got != "英语" {
			t.Fatalf("B2=%q", got)
		}
	})
}

// Item 15: Each returns the real Wait error first, then checks the parent context.
func TestEachContextSemantics(t *testing.T) {
	build := func(t *testing.T, rows [][]string) *excelizex.Workbook {
		t.Helper()
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := wb.File().SetSheetRow("Sheet1", "A1", &[]string{"姓名", "年龄"}); err != nil {
			t.Fatal(err)
		}
		for i, row := range rows {
			addr := fmt.Sprintf("A%d", 2+i)
			if err := wb.File().SetSheetRow("Sheet1", addr, &row); err != nil {
				t.Fatal(err)
			}
		}
		return wb
	}
	t.Run("last row cancels", func(t *testing.T) {
		wb := build(t, [][]string{{"甲", "1"}, {"乙", "2"}})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		seen := 0
		_, err := excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Each(ctx, func(c excelizex.Context, _ simpleRow) error {
				seen++
				if c.Row == 3 {
					cancel()
				}
				return nil
			}, excelizex.Concurrency(1))
		if !errors.Is(err, context.Canceled) || seen != 2 {
			t.Fatalf("err=%v seen=%d", err, seen)
		}
	})
	t.Run("empty data canceled", func(t *testing.T) {
		wb := build(t, nil)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Each(ctx, func(excelizex.Context, simpleRow) error { return nil }); !errors.Is(err, context.Canceled) {
			t.Fatalf("Each err=%v", err)
		}
		if _, _, err := excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Collect(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("Collect err=%v", err)
		}
	})
	t.Run("normal completion", func(t *testing.T) {
		wb := build(t, [][]string{{"甲", "1"}, {"乙", "2"}})
		res, err := excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Each(context.Background(), func(excelizex.Context, simpleRow) error { return nil })
		if err != nil || !res.Complete() {
			t.Fatalf("err=%v complete=%v", err, res.Complete())
		}
	})
	t.Run("failfast error wins over canceled parent", func(t *testing.T) {
		wb := build(t, [][]string{{"甲", "1"}})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		sentinel := errors.New("callback failed")
		_, err := excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Each(ctx, func(excelizex.Context, simpleRow) error {
				cancel()
				return sentinel
			}, excelizex.FailFast())
		if !errors.Is(err, sentinel) {
			t.Fatalf("err=%v", err)
		}
	})
	t.Run("first row cancels with next row", func(t *testing.T) {
		wb := build(t, [][]string{{"甲", "1"}, {"乙", "2"}})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		_, err := excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Each(ctx, func(excelizex.Context, simpleRow) error {
				cancel()
				return nil
			}, excelizex.Concurrency(1))
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err=%v", err)
		}
	})
}

type regValidator struct {
	got    []string
	mutate bool
}

func (v *regValidator) Validate(row any) error {
	v.got = append(v.got, fmt.Sprintf("%T", row))
	if v.mutate {
		rv := reflect.ValueOf(row)
		if rv.Kind() == reflect.Ptr && rv.Elem().Kind() == reflect.Struct {
			f := rv.Elem().FieldByName("Name")
			if f.IsValid() && f.CanSet() {
				f.SetString("校验改写")
			}
		}
	}
	return nil
}

type RegValidRow struct {
	Name string `excel:"姓名"`
	Age  int    `excel:"年龄"`
}

// Item 16: validators receive *Row consistently and mutations are visible.
func TestValidatorGetsRowPointer(t *testing.T) {
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	if err := wb.File().SetSheetRow("Sheet1", "A1", &[]string{"姓名", "年龄"}); err != nil {
		t.Fatal(err)
	}
	if err := wb.File().SetSheetRow("Sheet1", "A2", &[]string{"甲", "18"}); err != nil {
		t.Fatal(err)
	}
	for _, ptr := range []bool{false, true} {
		t.Run("collect-"+fmt.Sprint(ptr), func(t *testing.T) {
			v := &regValidator{mutate: true}
			var (
				rows []RegValidRow
				err  error
				res  *excelizex.Result
			)
			if ptr {
				var got []*RegValidRow
				got, res, err = excelizex.Read[*RegValidRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
					Validate(v).Collect(context.Background())
				if len(got) == 1 {
					rows = []RegValidRow{*got[0]}
				}
			} else {
				rows, res, err = excelizex.Read[RegValidRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
					Validate(v).Collect(context.Background())
			}
			if err != nil || res.HasErrors() || len(rows) != 1 || rows[0].Name != "校验改写" {
				t.Fatalf("rows=%+v errors=%v err=%v", rows, res.Errors(), err)
			}
			if len(v.got) != 1 || v.got[0] != "*excelizex_test.RegValidRow" {
				t.Fatalf("validator type=%v", v.got)
			}
		})
		t.Run("each-"+fmt.Sprint(ptr), func(t *testing.T) {
			v := &regValidator{mutate: true}
			var seenName string
			var (
				err error
				res *excelizex.Result
			)
			if ptr {
				res, err = excelizex.Read[*RegValidRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
					Validate(v).Each(context.Background(), func(_ excelizex.Context, row *RegValidRow) error {
					seenName = row.Name
					return nil
				})
			} else {
				res, err = excelizex.Read[RegValidRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
					Validate(v).Each(context.Background(), func(_ excelizex.Context, row RegValidRow) error {
					seenName = row.Name
					return nil
				})
			}
			if err != nil || res.HasErrors() || seenName != "校验改写" {
				t.Fatalf("seen=%q errors=%v err=%v", seenName, res.Errors(), err)
			}
			if len(v.got) != 1 || v.got[0] != "*excelizex_test.RegValidRow" {
				t.Fatalf("validator type=%v", v.got)
			}
		})
	}
}

// Item 17: EachMap rejects nil mapper/callback before starting work.
func TestEachMapNilArguments(t *testing.T) {
	build := func(t *testing.T, withRow bool) *excelizex.Workbook {
		t.Helper()
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := wb.File().SetSheetRow("Sheet1", "A1", &[]string{"姓名", "年龄"}); err != nil {
			t.Fatal(err)
		}
		if withRow {
			if err := wb.File().SetSheetRow("Sheet1", "A2", &[]string{"甲", "18"}); err != nil {
				t.Fatal(err)
			}
		}
		return wb
	}
	for _, withRow := range []bool{true, false} {
		t.Run(fmt.Sprintf("rows=%v", withRow), func(t *testing.T) {
			wb := build(t, withRow)
			mapperCalled := false
			cbCalled := false
			mapper := func(r simpleRow) (string, error) { mapperCalled = true; return r.Name, nil }
			cb := func(excelizex.Context, string) error { cbCalled = true; return nil }
			if _, err := excelizex.EachMap(
				excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})),
				context.Background(), nil, cb,
			); err == nil {
				t.Fatal("nil mapper: expected error")
			}
			if _, err := excelizex.EachMap(
				excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})),
				context.Background(), mapper, nil,
			); err == nil {
				t.Fatal("nil callback: expected error")
			}
			if mapperCalled || cbCalled {
				t.Fatalf("work started: mapper=%v callback=%v", mapperCalled, cbCalled)
			}
		})
	}
	t.Run("Each nil callback stays optional", func(t *testing.T) {
		wb := build(t, true)
		res, err := excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Each(context.Background(), nil)
		if err != nil || res.HasErrors() {
			t.Fatalf("err=%v errors=%v", err, res.Errors())
		}
	})
}
