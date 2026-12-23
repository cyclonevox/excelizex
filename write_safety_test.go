package excelizex_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	excelizex "github.com/cyclonevox/excelizex"
	"github.com/cyclonevox/excelizex/layout"
	"github.com/xuri/excelize/v2"
)

func reloadWorkbook(t *testing.T, wb *excelizex.Workbook) *excelizex.Workbook {
	t.Helper()
	var buf bytes.Buffer
	if err := wb.Save(&buf); err != nil {
		t.Fatal(err)
	}
	out, err := excelizex.Open(&buf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = out.Close() })

	return out
}

func mustCell(t *testing.T, wb *excelizex.Workbook, sheet, addr string) string {
	t.Helper()
	v, err := wb.File().GetCellValue(sheet, addr)
	if err != nil {
		t.Fatalf("GetCellValue(%q,%q): %v", sheet, addr, err)
	}

	return v
}

func mustSheetExists(t *testing.T, wb *excelizex.Workbook, sheet string) bool {
	t.Helper()
	idx, err := wb.File().GetSheetIndex(sheet)
	if err != nil {
		t.Fatal(err)
	}

	return idx != -1
}

func definedNames(wb *excelizex.Workbook) []excelize.DefinedName {
	return wb.File().GetDefinedName()
}

func hasDefinedName(names []excelize.DefinedName, name string) bool {
	for _, n := range names {
		if n.Name == name {
			return true
		}
	}

	return false
}

// Item 1: user sheets that merely share the companion suffix must be preserved.
func TestApplyPreservesUnownedCompanionSheets(t *testing.T) {
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	if err := wb.File().SetCellStr("Sheet1", "A1", "原表"); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"Sheet1_tree", "Sheet1_opts"} {
		if _, err := wb.File().NewSheet(s); err != nil {
			t.Fatal(err)
		}
		if err := wb.File().SetCellStr(s, "A1", "用户数据"); err != nil {
			t.Fatal(err)
		}
	}
	n := reloadWorkbook(t, wb)
	if err := excelizex.Write[simpleRow](n.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Template().Apply(); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"Sheet1_tree", "Sheet1_opts"} {
		if !mustSheetExists(t, n, s) {
			t.Fatalf("%s was deleted", s)
		}
		if got := mustCell(t, n, s, "A1"); got != "用户数据" {
			t.Fatalf("%s!A1 = %q", s, got)
		}
	}
	if got := mustCell(t, n, "Sheet1", "A1"); got != "姓名" {
		t.Fatalf("Sheet1!A1 = %q", got)
	}
}

type regionRow struct {
	Name     string `excel:"姓名"`
	Province string `excel:"省"`
	City     string `excel:"市"`
}

// Item 1: an unowned companion sheet needed by dropdown/cascade must fail before mutation.
func TestCascadeRejectsUnownedCompanionSheetBeforeMutation(t *testing.T) {
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	if err := wb.File().SetCellStr("Sheet1", "A1", "主表原值"); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"Sheet1_tree", "Sheet1_opts"} {
		if _, err := wb.File().NewSheet(s); err != nil {
			t.Fatal(err)
		}
		if err := wb.File().SetCellStr(s, "A1", "原值"); err != nil {
			t.Fatal(err)
		}
	}
	if err := wb.File().SetDefinedName(&excelize.DefinedName{
		Name:     "UserRange",
		RefersTo: "'Sheet1_tree'!$A$1",
		Scope:    "Sheet1",
	}); err != nil {
		t.Fatal(err)
	}
	n := reloadWorkbook(t, wb)
	err := excelizex.Write[regionRow](n.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Cascade("市", "省", map[string][]string{"浙江": {"杭州"}}).
		Template().Apply()
	if err == nil {
		t.Fatal("expected companion ownership conflict")
	}
	if got := mustCell(t, n, "Sheet1", "A1"); got != "主表原值" {
		t.Fatalf("target sheet mutated: A1=%q", got)
	}
	for _, s := range []string{"Sheet1_tree", "Sheet1_opts"} {
		if got := mustCell(t, n, s, "A1"); got != "原值" {
			t.Fatalf("%s mutated: A1=%q", s, got)
		}
	}
	if !hasDefinedName(definedNames(n), "UserRange") {
		t.Fatalf("UserRange removed: %v", definedNames(n))
	}
}

func TestDropdownRejectsUnownedOptionsSheetBeforeMutation(t *testing.T) {
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	if err := wb.File().SetCellStr("Sheet1", "A1", "主表原值"); err != nil {
		t.Fatal(err)
	}
	if _, err := wb.File().NewSheet("Sheet1_opts"); err != nil {
		t.Fatal(err)
	}
	if err := wb.File().SetCellStr("Sheet1_opts", "A1", "用户选项"); err != nil {
		t.Fatal(err)
	}
	n := reloadWorkbook(t, wb)
	err := excelizex.Write[simpleRow](n.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Dropdown("姓名", []string{"甲", "乙"}).
		Template().Apply()
	if err == nil {
		t.Fatal("expected options sheet ownership conflict")
	}
	if got := mustCell(t, n, "Sheet1", "A1"); got != "主表原值" {
		t.Fatalf("target sheet mutated: A1=%q", got)
	}
	if got := mustCell(t, n, "Sheet1_opts", "A1"); got != "用户选项" {
		t.Fatalf("user options sheet mutated: A1=%q", got)
	}
}

func TestOwnedCompanionLifecycleAcrossReopen(t *testing.T) {
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	sheet := "导出"
	write := func(tree map[string][]string) error {
		return excelizex.Write[regionRow](wb.Sheet(sheet).WithLayout(layout.HeaderData{})).
			Dropdown("姓名", []string{"甲", "乙"}).
			Cascade("市", "省", tree).
			Template().Apply()
	}
	if err := write(map[string][]string{"浙江": {"杭州"}}); err != nil {
		t.Fatal(err)
	}
	if !mustSheetExists(t, wb, "导出_opts") || !mustSheetExists(t, wb, "导出_tree") {
		t.Fatal("expected owned companion sheets")
	}
	if err := wb.File().SetDefinedName(&excelize.DefinedName{
		Name:     "UserRange",
		RefersTo: "'导出_tree'!$A$1",
		Scope:    "导出",
	}); err != nil {
		t.Fatal(err)
	}

	// Repeated Apply after save/reopen must reuse owned sheets without duplicate names.
	n := reloadWorkbook(t, wb)
	writeOn := func(target *excelizex.Workbook, tree map[string][]string) error {
		return excelizex.Write[regionRow](target.Sheet(sheet).WithLayout(layout.HeaderData{})).
			Dropdown("姓名", []string{"甲", "乙"}).
			Cascade("市", "省", tree).
			Template().Apply()
	}
	if err := writeOn(n, map[string][]string{"浙江": {"宁波"}}); err != nil {
		t.Fatal(err)
	}
	if got := mustCell(t, n, "导出_tree", "A1"); got != "宁波" {
		t.Fatalf("tree sheet not refreshed: A1=%q", got)
	}
	names := definedNames(n)
	seen := map[string]int{}
	for _, dn := range names {
		seen[dn.Name+"|"+dn.Scope]++
	}
	for k, c := range seen {
		if c != 1 {
			t.Fatalf("duplicate defined name %s: %d (%v)", k, c, names)
		}
	}
	if !hasDefinedName(names, "UserRange") {
		t.Fatalf("UserRange removed after repeat Apply: %v", names)
	}

	// Applying without dropdown/cascade cleans owned companion sheets but keeps user names.
	n2 := reloadWorkbook(t, n)
	if err := excelizex.Write[regionRow](n2.Sheet(sheet).WithLayout(layout.HeaderData{})).
		Template().Apply(); err != nil {
		t.Fatal(err)
	}
	if mustSheetExists(t, n2, "导出_opts") || mustSheetExists(t, n2, "导出_tree") {
		t.Fatal("owned companion sheets should be cleaned up")
	}
	if !hasDefinedName(definedNames(n2), "UserRange") {
		t.Fatalf("UserRange removed on cleanup: %v", definedNames(n2))
	}
	if len(definedNames(n2)) != 1 {
		t.Fatalf("library names left behind: %v", definedNames(n2))
	}
}

func TestLongSheetNameCompanionCollision(t *testing.T) {
	base := strings.Repeat("长", 26)
	s1, s2 := base+"A", base+"B"
	companion := base + "_opts"
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	if err := excelizex.Write[simpleRow](wb.Sheet(s1).WithLayout(layout.HeaderData{})).
		Dropdown("姓名", []string{"甲", "乙"}).
		Rows(simpleRow{Name: "人", Age: 1}).
		Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := wb.File().NewSheet(s2); err != nil {
		t.Fatal(err)
	}
	if err := wb.File().SetCellStr(s2, "A1", "原始B"); err != nil {
		t.Fatal(err)
	}
	err := excelizex.Write[simpleRow](wb.Sheet(s2).WithLayout(layout.HeaderData{})).
		Dropdown("姓名", []string{"丙", "丁"}).
		Template().Apply()
	if err == nil {
		t.Fatal("expected truncation collision error")
	}
	if got := mustCell(t, wb, s2, "A1"); got != "原始B" {
		t.Fatalf("colliding target mutated: A1=%q", got)
	}
	if got := mustCell(t, wb, companion, "A1"); got != "甲" {
		t.Fatalf("owner options sheet mutated: A1=%q", got)
	}
	// Without options, s2 may still be written and must leave s1's companion alone.
	if err := excelizex.Write[simpleRow](wb.Sheet(s2).WithLayout(layout.HeaderData{})).
		Template().Apply(); err != nil {
		t.Fatal(err)
	}
	if !mustSheetExists(t, wb, companion) {
		t.Fatal("other sheet's companion deleted")
	}
}

type extendRow struct {
	Name  string            `excel:"名"`
	Extra map[string]string `excel:",extend"`
}

// Item 7: explicit and inferred extend headers use the same preflight validation.
func TestExtendHeaderValidationBeforeMutation(t *testing.T) {
	cases := []struct {
		name  string
		write func(wb *excelizex.Workbook) error
	}{
		{
			name: "explicit leading space",
			write: func(wb *excelizex.Workbook) error {
				return excelizex.Write[extendRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
					Extend(" 名 ").Rows(extendRow{Name: "人", Extra: map[string]string{" 名 ": "x"}}).Apply()
			},
		},
		{
			name: "explicit blank",
			write: func(wb *excelizex.Workbook) error {
				return excelizex.Write[extendRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
					Extend(" ").Rows(extendRow{Name: "人"}).Apply()
			},
		},
		{
			name: "explicit collision",
			write: func(wb *excelizex.Workbook) error {
				return excelizex.Write[extendRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
					Extend("名").Rows(extendRow{Name: "人"}).Apply()
			},
		},
		{
			name: "explicit duplicate",
			write: func(wb *excelizex.Workbook) error {
				return excelizex.Write[extendRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
					Extend("科", "科").Rows(extendRow{Name: "人"}).Apply()
			},
		},
		{
			name: "inferred leading space",
			write: func(wb *excelizex.Workbook) error {
				return excelizex.Write[extendRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
					Rows(extendRow{Name: "人", Extra: map[string]string{" 科 ": "x"}}).Apply()
			},
		},
		{
			name: "inferred blank",
			write: func(wb *excelizex.Workbook) error {
				return excelizex.Write[extendRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
					Rows(extendRow{Name: "人", Extra: map[string]string{" ": "x"}}).Apply()
			},
		},
		{
			name: "inferred collision",
			write: func(wb *excelizex.Workbook) error {
				return excelizex.Write[extendRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
					Rows(extendRow{Name: "人", Extra: map[string]string{"名": "x"}}).Apply()
			},
		},
		{
			name: "stream explicit leading space",
			write: func(wb *excelizex.Workbook) error {
				called := false
				err := excelizex.Write[extendRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
					Extend(" 科 ").
					Stream(func(yield func(extendRow) error) error {
						called = true
						return yield(extendRow{Name: "人", Extra: map[string]string{" 科 ": "x"}})
					}).Apply()
				if !called && err == nil {
					return errors.New("expected validation error before stream source")
				}
				return err
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wb := excelizex.New()
			t.Cleanup(func() { _ = wb.Close() })
			if err := wb.File().SetCellStr("Sheet1", "A1", "旧内容"); err != nil {
				t.Fatal(err)
			}
			if err := tc.write(wb); err == nil {
				t.Fatal("expected error")
			}
			if got := mustCell(t, wb, "Sheet1", "A1"); got != "旧内容" {
				t.Fatalf("sheet mutated before validation: A1=%q", got)
			}
		})
	}
}

func TestExtendHeaderValidRoundTrips(t *testing.T) {
	t.Run("explicit", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := excelizex.Write[extendRow](wb.Sheet("成绩").WithLayout(layout.HeaderData{})).
			Extend("科目").Rows(extendRow{Name: "甲", Extra: map[string]string{"科目": "语文"}}).Apply(); err != nil {
			t.Fatal(err)
		}
		n := reloadWorkbook(t, wb)
		got, res, err := excelizex.Read[extendRow](n.Sheet("成绩").WithLayout(layout.HeaderData{})).
			Collect(context.Background())
		if err != nil || res.HasErrors() || len(got) != 1 || got[0].Extra["科目"] != "语文" {
			t.Fatalf("rows=%+v errors=%v err=%v", got, res.Errors(), err)
		}
	})
	t.Run("inferred", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := excelizex.Write[extendRow](wb.Sheet("成绩").WithLayout(layout.HeaderData{})).
			Rows(extendRow{Name: "甲", Extra: map[string]string{"数学": "90", "语文": "80"}}).Apply(); err != nil {
			t.Fatal(err)
		}
		n := reloadWorkbook(t, wb)
		got, res, err := excelizex.Read[extendRow](n.Sheet("成绩").WithLayout(layout.HeaderData{})).
			Collect(context.Background())
		if err != nil || res.HasErrors() || len(got) != 1 || got[0].Extra["数学"] != "90" || got[0].Extra["语文"] != "80" {
			t.Fatalf("rows=%+v errors=%v err=%v", got, res.Errors(), err)
		}
	})
	t.Run("stream", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := excelizex.Write[extendRow](wb.Sheet("成绩").WithLayout(layout.HeaderData{})).
			Extend("科目").
			Stream(func(yield func(extendRow) error) error {
				return yield(extendRow{Name: "甲", Extra: map[string]string{"科目": "英语"}})
			}).Apply(); err != nil {
			t.Fatal(err)
		}
		n := reloadWorkbook(t, wb)
		got, res, err := excelizex.Read[extendRow](n.Sheet("成绩").WithLayout(layout.HeaderData{})).
			Collect(context.Background())
		if err != nil || res.HasErrors() || len(got) != 1 || got[0].Extra["科目"] != "英语" {
			t.Fatalf("rows=%+v errors=%v err=%v", got, res.Errors(), err)
		}
	})
}

type streamNoticeRow struct {
	Notice string `excel:"notice"`
	Name   string `excel:"姓名"`
}

type RegNoticeAddr struct {
	Note string `excel:"notice"`
	City string `excel:"市"`
}

type regNoticeEmbed struct {
	*RegNoticeAddr
	Province string `excel:"省"`
}

type regNoticeInline struct {
	N        *RegNoticeAddr `excel:",inline"`
	Province string         `excel:"省"`
}

func TestNoticeInlinePaths(t *testing.T) {
	t.Run("nil anonymous inline pointer rows value", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		v := regNoticeEmbed{Province: "甲"}
		if err := excelizex.Write[regNoticeEmbed](wb.Sheet("Sheet1")).
			Rows(v).Apply(); err != nil {
			t.Fatal(err)
		}
		if got := mustCell(t, wb, "Sheet1", "A1"); got != "" {
			t.Fatalf("A1=%q", got)
		}
		if v.RegNoticeAddr != nil {
			t.Fatalf("export allocated nil embed: %+v", v.RegNoticeAddr)
		}
	})
	t.Run("nil anonymous inline pointer rows pointer", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		v := regNoticeEmbed{Province: "甲"}
		if err := excelizex.Write[*regNoticeEmbed](wb.Sheet("Sheet1")).
			Rows(&v).Apply(); err != nil {
			t.Fatal(err)
		}
		if got := mustCell(t, wb, "Sheet1", "A1"); got != "" || v.RegNoticeAddr != nil {
			t.Fatalf("A1=%q embed=%+v", got, v.RegNoticeAddr)
		}
	})
	t.Run("named inline notice path rows", func(t *testing.T) {
		for _, ptr := range []bool{false, true} {
			wb := excelizex.New()
			t.Cleanup(func() { _ = wb.Close() })
			v := regNoticeInline{N: &RegNoticeAddr{Note: "notice text", City: "杭州"}, Province: "浙江"}
			var err error
			if ptr {
				err = excelizex.Write[*regNoticeInline](wb.Sheet("Sheet1")).Rows(&v).Apply()
			} else {
				err = excelizex.Write[regNoticeInline](wb.Sheet("Sheet1")).Rows(v).Apply()
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := mustCell(t, wb, "Sheet1", "A1"); got != "notice text" {
				t.Fatalf("ptr=%v A1=%q", ptr, got)
			}
			n := reloadWorkbook(t, wb)
			_, _, err = excelizex.Read[regNoticeInline](n.Sheet("Sheet1").WithNotice("notice text")).
				Collect(context.Background())
			if err != nil {
				t.Fatalf("ptr=%v read err=%v", ptr, err)
			}
		}
	})
	t.Run("nil and named inline stream", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := excelizex.Write[regNoticeEmbed](wb.Sheet("Nil")).
			Stream(func(yield func(regNoticeEmbed) error) error {
				return yield(regNoticeEmbed{Province: "甲"})
			}).Apply(); err != nil {
			t.Fatal(err)
		}
		if got := mustCell(t, wb, "Nil", "A1"); got != "" {
			t.Fatalf("nil stream A1=%q", got)
		}
		if err := excelizex.Write[regNoticeInline](wb.Sheet("Named")).
			Stream(func(yield func(regNoticeInline) error) error {
				return yield(regNoticeInline{N: &RegNoticeAddr{Note: "stream notice"}, Province: "甲"})
			}).Apply(); err != nil {
			t.Fatal(err)
		}
		if got := mustCell(t, wb, "Named", "A1"); got != "stream notice" {
			t.Fatalf("named stream A1=%q", got)
		}
	})
	t.Run("explicit notice wins", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		v := regNoticeInline{N: &RegNoticeAddr{Note: "row notice"}, Province: "甲"}
		if err := excelizex.Write[regNoticeInline](wb.Sheet("Rows").WithNotice("explicit")).
			Rows(v).Apply(); err != nil {
			t.Fatal(err)
		}
		if got := mustCell(t, wb, "Rows", "A1"); got != "explicit" {
			t.Fatalf("rows A1=%q", got)
		}
		if err := excelizex.Write[regNoticeInline](wb.Sheet("Stream").WithNotice("explicit")).
			Stream(func(yield func(regNoticeInline) error) error { return yield(v) }).Apply(); err != nil {
			t.Fatal(err)
		}
		if got := mustCell(t, wb, "Stream", "A1"); got != "explicit" {
			t.Fatalf("stream A1=%q", got)
		}
	})
}

// Item 8: Stream derives notice from the first row exactly like Rows.
func TestStreamNoticeBehavior(t *testing.T) {
	t.Run("notice from first row", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		srcCalls, yields := 0, 0
		err := excelizex.Write[streamNoticeRow](wb.Sheet("Sheet1").WithLayout(layout.NoticeHeaderData{})).
			Stream(func(yield func(streamNoticeRow) error) error {
				srcCalls++
				if err := yield(streamNoticeRow{Notice: "提示一", Name: "甲"}); err != nil {
					return err
				}
				yields++
				if err := yield(streamNoticeRow{Notice: "提示二", Name: "乙"}); err != nil {
					return err
				}
				yields++

				return nil
			}).Apply()
		if err != nil {
			t.Fatal(err)
		}
		if srcCalls != 1 || yields != 2 {
			t.Fatalf("source calls=%d yields=%d", srcCalls, yields)
		}
		n := reloadWorkbook(t, wb)
		if got := mustCell(t, n, "Sheet1", "A1"); got != "提示一" {
			t.Fatalf("notice A1=%q", got)
		}
		rows, res, err := excelizex.Read[streamNoticeRow](n.Sheet("Sheet1").
			WithLayout(layout.NoticeHeaderData{}).WithNotice("提示一")).
			Collect(context.Background())
		if err != nil || res.HasErrors() || len(rows) != 2 || rows[0].Name != "甲" || rows[1].Name != "乙" {
			t.Fatalf("rows=%+v errors=%v err=%v", rows, res.Errors(), err)
		}
	})
	t.Run("explicit notice wins", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := excelizex.Write[streamNoticeRow](wb.Sheet("Sheet1").WithLayout(layout.NoticeHeaderData{}).
			WithNotice("固定提示")).
			Stream(func(yield func(streamNoticeRow) error) error {
				return yield(streamNoticeRow{Notice: "行提示", Name: "甲"})
			}).Apply(); err != nil {
			t.Fatal(err)
		}
		if got := mustCell(t, wb, "Sheet1", "A1"); got != "固定提示" {
			t.Fatalf("A1=%q", got)
		}
	})
	t.Run("empty stream", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := excelizex.Write[streamNoticeRow](wb.Sheet("Sheet1").WithLayout(layout.NoticeHeaderData{})).
			Stream(func(yield func(streamNoticeRow) error) error { return nil }).Apply(); err != nil {
			t.Fatal(err)
		}
		if got := mustCell(t, wb, "Sheet1", "A2"); got != "姓名" {
			t.Fatalf("header A2=%q", got)
		}
		if got := mustCell(t, wb, "Sheet1", "A1"); got != "" {
			t.Fatalf("empty stream notice A1=%q", got)
		}
	})
	t.Run("empty stream explicit notice", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := excelizex.Write[streamNoticeRow](wb.Sheet("Sheet1").WithLayout(layout.NoticeHeaderData{}).
			WithNotice("空表提示")).
			Stream(func(yield func(streamNoticeRow) error) error { return nil }).Apply(); err != nil {
			t.Fatal(err)
		}
		if got := mustCell(t, wb, "Sheet1", "A1"); got != "空表提示" {
			t.Fatalf("A1=%q", got)
		}
	})
	t.Run("source error propagates", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		sentinel := errors.New("source failed")
		err := excelizex.Write[streamNoticeRow](wb.Sheet("Sheet1").WithLayout(layout.NoticeHeaderData{})).
			Stream(func(yield func(streamNoticeRow) error) error {
				if err := yield(streamNoticeRow{Notice: "提示", Name: "甲"}); err != nil {
					return err
				}
				return sentinel
			}).Apply()
		if !errors.Is(err, sentinel) {
			t.Fatalf("err=%v", err)
		}
	})
}

type groupedErrRow struct {
	Name string `excel:"姓名"`
	Age  int    `excel:"年龄"`
}

// Items 9/10: WriteErrors only appends/updates the leaf header and keeps merges/notice.
func TestWriteErrorsGroupedPreservesHeadersAndMerges(t *testing.T) {
	t.Run("grouped no notice", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		lyt := layout.Grouped{Groups: []layout.Group{{Title: "基本信息", Span: 2}}}
		s := wb.Sheet("Sheet1").WithLayout(lyt)
		if err := excelizex.Write[groupedErrRow](s).Rows(groupedErrRow{Name: "甲", Age: 1}).Apply(); err != nil {
			t.Fatal(err)
		}
		if err := wb.File().SetCellStr("Sheet1", "B3", "bad"); err != nil {
			t.Fatal(err)
		}
		_, res, err := excelizex.Read[groupedErrRow](s).Collect(context.Background())
		if err != nil || !res.HasErrors() {
			t.Fatalf("err=%v errors=%v", err, res.Errors())
		}
		if err := wb.WriteErrors(res); err != nil {
			t.Fatal(err)
		}
		n := reloadWorkbook(t, wb)
		merges, err := n.File().GetMergeCells("Sheet1")
		if err != nil {
			t.Fatal(err)
		}
		if mustCell(t, n, "Sheet1", "A1") != "基本信息" || mustCell(t, n, "Sheet1", "C2") != "错误原因" {
			rows, _ := n.File().GetRows("Sheet1")
			t.Fatalf("rows=%q", rows)
		}
		if len(merges) != 1 || merges[0].GetStartAxis() != "A1" || merges[0].GetEndAxis() != "B1" {
			t.Fatalf("merges=%v", merges)
		}
		if mustCell(t, n, "Sheet1", "C1") != "" {
			t.Fatalf("upper row mutated: C1=%q", mustCell(t, n, "Sheet1", "C1"))
		}
	})
	t.Run("grouped with notice", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		lyt := layout.Grouped{HasNotice: true, Groups: []layout.Group{{Title: "基本信息", Span: 2}}}
		s := wb.Sheet("Sheet1").WithLayout(lyt).WithNotice("提示行")
		if err := excelizex.Write[groupedErrRow](s).Rows(groupedErrRow{Name: "甲", Age: 1}).Apply(); err != nil {
			t.Fatal(err)
		}
		if err := wb.File().SetCellStr("Sheet1", "B4", "bad"); err != nil {
			t.Fatal(err)
		}
		_, res, err := excelizex.Read[groupedErrRow](s).Collect(context.Background())
		if err != nil || !res.HasErrors() {
			t.Fatalf("err=%v errors=%v", err, res.Errors())
		}
		if err := wb.WriteErrors(res); err != nil {
			t.Fatal(err)
		}
		n := reloadWorkbook(t, wb)
		if mustCell(t, n, "Sheet1", "A1") != "提示行" ||
			mustCell(t, n, "Sheet1", "A2") != "基本信息" ||
			mustCell(t, n, "Sheet1", "C3") != "错误原因" {
			rows, _ := n.File().GetRows("Sheet1")
			t.Fatalf("rows=%q", rows)
		}
		merges, err := n.File().GetMergeCells("Sheet1")
		if err != nil {
			t.Fatal(err)
		}
		if len(merges) != 1 || merges[0].GetStartAxis() != "A2" || merges[0].GetEndAxis() != "B2" {
			t.Fatalf("merges=%v", merges)
		}
	})
	t.Run("stacked leaf only", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := wb.File().SetSheetRow("Sheet1", "A1", &[]string{"上方标题", ""}); err != nil {
			t.Fatal(err)
		}
		if err := wb.File().SetSheetRow("Sheet1", "A2", &[]string{"姓名", "年龄"}); err != nil {
			t.Fatal(err)
		}
		if err := wb.File().SetSheetRow("Sheet1", "A3", &[]string{"甲", "bad"}); err != nil {
			t.Fatal(err)
		}
		lyt := layout.Stacked{}
		_, res, err := excelizex.Read[groupedErrRow](wb.Sheet("Sheet1").WithLayout(lyt)).Collect(context.Background())
		if err != nil || !res.HasErrors() {
			t.Fatalf("err=%v errors=%v", err, res.Errors())
		}
		if err := wb.WriteErrors(res); err != nil {
			t.Fatal(err)
		}
		n := reloadWorkbook(t, wb)
		if mustCell(t, n, "Sheet1", "A1") != "上方标题" || mustCell(t, n, "Sheet1", "C1") != "" ||
			mustCell(t, n, "Sheet1", "C2") != "错误原因" {
			rows, _ := n.File().GetRows("Sheet1")
			t.Fatalf("rows=%q", rows)
		}
	})
}

func TestWriteErrorsUpdatesExistingMiddleErrorColumn(t *testing.T) {
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	if err := wb.File().SetSheetRow("Sheet1", "A1", &[]string{"姓名", "错误原因", "年龄", "备注"}); err != nil {
		t.Fatal(err)
	}
	if err := wb.File().SetSheetRow("Sheet1", "A2", &[]string{"甲", "旧错", "bad", "保留"}); err != nil {
		t.Fatal(err)
	}
	readAndRewrite := func(target *excelizex.Workbook) {
		t.Helper()
		_, res, err := excelizex.Read[simpleRow](target.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Collect(context.Background())
		if err != nil || !res.HasErrors() {
			t.Fatalf("err=%v errors=%v", err, res.Errors())
		}
		if err := target.WriteErrors(res); err != nil {
			t.Fatal(err)
		}
	}
	readAndRewrite(wb)
	n := reloadWorkbook(t, wb)
	rows, err := n.File().GetRows("Sheet1")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows[0]) != 4 || rows[0][1] != "错误原因" {
		t.Fatalf("headers=%q", rows[0])
	}
	if rows[1][0] != "甲" || rows[1][1] == "旧错" || rows[1][1] == "" || rows[1][2] != "bad" || rows[1][3] != "保留" {
		t.Fatalf("row=%q", rows[1])
	}
	// Read and rewrite again: must still update the same column, no new column.
	readAndRewrite(n)
	n2 := reloadWorkbook(t, n)
	rows2, err := n2.File().GetRows("Sheet1")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows2[0]) != 4 || rows2[0][1] != "错误原因" {
		t.Fatalf("headers after second rewrite=%q", rows2[0])
	}
	if rows2[1][2] != "bad" || rows2[1][3] != "保留" {
		t.Fatalf("row after second rewrite=%q", rows2[1])
	}
}

func TestWriteErrorsShortRow(t *testing.T) {
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	if err := wb.File().SetSheetRow("Sheet1", "A1", &[]string{"姓名", "年龄", "等级"}); err != nil {
		t.Fatal(err)
	}
	if err := wb.File().SetSheetRow("Sheet1", "A2", &[]string{"甲", "bad"}); err != nil {
		t.Fatal(err)
	}
	_, res, err := excelizex.Read[StudentRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Collect(context.Background())
	if err != nil || !res.HasErrors() {
		t.Fatalf("err=%v errors=%v", err, res.Errors())
	}
	if err := wb.WriteErrors(res); err != nil {
		t.Fatal(err)
	}
	n := reloadWorkbook(t, wb)
	if mustCell(t, n, "Sheet1", "A2") != "甲" || mustCell(t, n, "Sheet1", "B2") != "bad" ||
		mustCell(t, n, "Sheet1", "D2") == "" {
		rows, _ := n.File().GetRows("Sheet1")
		t.Fatalf("rows=%q", rows)
	}
}

// Item 12: Errors returns deep copies.
func TestErrorsDeepCopy(t *testing.T) {
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	if err := wb.File().SetSheetRow("Sheet1", "A1", &[]string{"姓名", "年龄"}); err != nil {
		t.Fatal(err)
	}
	if err := wb.File().SetSheetRow("Sheet1", "A2", &[]string{"甲", "bad"}); err != nil {
		t.Fatal(err)
	}
	if err := wb.File().SetSheetRow("Sheet1", "A3", &[]string{"乙", "worse"}); err != nil {
		t.Fatal(err)
	}
	_, res, err := excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	first := res.Errors()
	first[0].Messages[0] = "MUT"
	first[0].RawCells[0] = "MUT"
	second := res.Errors()
	if second[0].Messages[0] == "MUT" || second[0].RawCells[0] == "MUT" {
		t.Fatalf("Errors did not deep copy: %+v", second)
	}
	if err := wb.WriteErrors(res); err != nil {
		t.Fatal(err)
	}
	rows, err := wb.File().GetRows("Sheet1")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(fmt.Sprint(rows), "MUT") {
		t.Fatalf("mutated copy leaked into sheet: %q", rows)
	}
}

// Item 11: partial scans must refuse destructive WriteErrors.
func TestWriteErrorsRefusesIncompleteScan(t *testing.T) {
	buildBad := func(t *testing.T) *excelizex.Workbook {
		t.Helper()
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := wb.File().SetSheetRow("Sheet1", "A1", &[]string{"姓名", "年龄"}); err != nil {
			t.Fatal(err)
		}
		if err := wb.File().SetSheetRow("Sheet1", "A2", &[]string{"甲", "bad"}); err != nil {
			t.Fatal(err)
		}
		if err := wb.File().SetSheetRow("Sheet1", "A3", &[]string{"乙", "worse"}); err != nil {
			t.Fatal(err)
		}
		return wb
	}
	assertUnchanged := func(t *testing.T, wb *excelizex.Workbook) {
		t.Helper()
		rows, err := wb.File().GetRows("Sheet1")
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 3 || len(rows[0]) != 2 || rows[2][0] != "乙" {
			t.Fatalf("sheet mutated on refused WriteErrors: %q", rows)
		}
	}
	t.Run("collect failfast", func(t *testing.T) {
		wb := buildBad(t)
		_, res, err := excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			SetFailFast().Collect(context.Background())
		if err == nil || res == nil || len(res.Errors()) != 1 {
			t.Fatalf("err=%v res=%+v", err, res)
		}
		if err := wb.WriteErrors(res); err == nil {
			t.Fatal("expected incomplete-scan error")
		}
		assertUnchanged(t, wb)
	})
	t.Run("each failfast", func(t *testing.T) {
		wb := buildBad(t)
		res, err := excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Each(context.Background(), func(excelizex.Context, simpleRow) error { return nil }, excelizex.FailFast())
		if err == nil || res == nil {
			t.Fatalf("err=%v res=%+v", err, res)
		}
		if err := wb.WriteErrors(res); err == nil {
			t.Fatal("expected incomplete-scan error")
		}
		assertUnchanged(t, wb)
	})
	t.Run("each canceled partial", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := wb.File().SetSheetRow("Sheet1", "A1", &[]string{"姓名", "年龄"}); err != nil {
			t.Fatal(err)
		}
		if err := wb.File().SetSheetRow("Sheet1", "A2", &[]string{"甲", "bad"}); err != nil {
			t.Fatal(err)
		}
		if err := wb.File().SetSheetRow("Sheet1", "A3", &[]string{"乙", "20"}); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		res, err := excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Each(ctx, func(c excelizex.Context, _ simpleRow) error {
				if c.Row == 3 {
					cancel()
				}
				return nil
			}, excelizex.Concurrency(1))
		if !errors.Is(err, context.Canceled) || res == nil || !res.HasErrors() {
			t.Fatalf("err=%v res=%+v", err, res)
		}
		if err := wb.WriteErrors(res); err == nil {
			t.Fatal("expected incomplete-scan error")
		}
		rows, _ := wb.File().GetRows("Sheet1")
		if len(rows) != 3 || rows[0][0] != "姓名" {
			t.Fatalf("sheet mutated: %q", rows)
		}
	})
	t.Run("eachmap failfast", func(t *testing.T) {
		wb := buildBad(t)
		res, err := excelizex.EachMap(
			excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})),
			context.Background(),
			func(r simpleRow) (string, error) { return r.Name, nil },
			func(excelizex.Context, string) error { return nil },
			excelizex.FailFast(),
		)
		if err == nil || res == nil {
			t.Fatalf("err=%v res=%+v", err, res)
		}
		if err := wb.WriteErrors(res); err == nil {
			t.Fatal("expected incomplete-scan error")
		}
		assertUnchanged(t, wb)
	})
	t.Run("failfast normal completion", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := wb.File().SetSheetRow("Sheet1", "A1", &[]string{"姓名", "年龄"}); err != nil {
			t.Fatal(err)
		}
		if err := wb.File().SetSheetRow("Sheet1", "A2", &[]string{"甲", "20"}); err != nil {
			t.Fatal(err)
		}
		_, res, err := excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			SetFailFast().Collect(context.Background())
		if err != nil || res.HasErrors() || !res.Complete() {
			t.Fatalf("err=%v errors=%v complete=%v", err, res.Errors(), res.Complete())
		}
		res2, err := excelizex.Read[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Each(context.Background(), func(excelizex.Context, simpleRow) error { return nil }, excelizex.FailFast())
		if err != nil || res2.HasErrors() || !res2.Complete() {
			t.Fatalf("err=%v errors=%v complete=%v", err, res2.Errors(), res2.Complete())
		}
	})
}

// Item 19: Rows appends on a reused builder; a new builder replaces the batch.
func TestBuilderReuseAppendsRows(t *testing.T) {
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	b := excelizex.Write[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{}))
	if err := b.Rows(simpleRow{Name: "甲", Age: 1}).Apply(); err != nil {
		t.Fatal(err)
	}
	if err := b.Rows(simpleRow{Name: "乙", Age: 2}).Apply(); err != nil {
		t.Fatal(err)
	}
	rows, err := wb.File().GetRows("Sheet1")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[1][0] != "甲" || rows[2][0] != "乙" {
		t.Fatalf("rows=%q", rows)
	}
	if err := excelizex.Write[simpleRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Rows(simpleRow{Name: "丙", Age: 3}).Apply(); err != nil {
		t.Fatal(err)
	}
	rows, err = wb.File().GetRows("Sheet1")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[1][0] != "丙" {
		t.Fatalf("new builder did not replace batch: %q", rows)
	}
}

// Item 20: default time output stays date-only; explicit layout keeps full time and offset.
func TestTimeLayoutRoundTrip(t *testing.T) {
	type row struct {
		Default time.Time `excel:"默认"`
		Custom  time.Time `excel:"完整" time:"2006-01-02T15:04:05Z07:00"`
	}
	v, err := time.Parse(time.RFC3339, "2026-12-23T18:25:03+08:00")
	if err != nil {
		t.Fatal(err)
	}
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	if err := excelizex.Write[row](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Rows(row{Default: v, Custom: v}).Apply(); err != nil {
		t.Fatal(err)
	}
	if got := mustCell(t, wb, "Sheet1", "A2"); got != "2026-12-23" {
		t.Fatalf("default time=%q", got)
	}
	if got := mustCell(t, wb, "Sheet1", "B2"); got != "2026-12-23T18:25:03+08:00" {
		t.Fatalf("custom time=%q", got)
	}
	n := reloadWorkbook(t, wb)
	rows, res, err := excelizex.Read[row](n.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Collect(context.Background())
	if err != nil || res.HasErrors() || len(rows) != 1 {
		t.Fatalf("rows=%+v errors=%v err=%v", rows, res.Errors(), err)
	}
	if !rows[0].Custom.Equal(v) || rows[0].Custom.Format("Z07:00") != "+08:00" {
		t.Fatalf("custom round-trip=%v", rows[0].Custom)
	}
}

// Items 22/23/24: README-style flows work end to end.
func TestReadmeFlowsRoundTrip(t *testing.T) {
	const noticeText = "请填写信息"
	t.Run("shared notice constant", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := excelizex.Write[StudentRow](wb.Sheet("Sheet1").WithLayout(layout.NoticeHeaderData{}).
			WithNotice(noticeText)).
			Dropdown("等级", []string{"A", "B"}).
			Template().Apply(); err != nil {
			t.Fatal(err)
		}
		if err := wb.File().SetSheetRow("Sheet1", "A3", &[]string{"张三", "18", "A"}); err != nil {
			t.Fatal(err)
		}
		n := reloadWorkbook(t, wb)
		rows, res, err := excelizex.Read[StudentRow](n.Sheet("Sheet1").WithLayout(layout.NoticeHeaderData{}).
			WithNotice(noticeText)).Collect(context.Background())
		if err != nil || res.HasErrors() || len(rows) != 1 || rows[0].Grade != 1 {
			t.Fatalf("rows=%+v errors=%v err=%v", rows, res.Errors(), err)
		}
	})
	t.Run("cascade region type", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := excelizex.Write[regionRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Cascade("市", "省", map[string][]string{"浙江": {"杭州", "宁波"}, "江苏": {"南京", "苏州"}}).
			Template().Apply(); err != nil {
			t.Fatal(err)
		}
	})
}
