package excelizex_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	excelizex "github.com/cyclonevox/excelizex"
	"github.com/cyclonevox/excelizex/layout"
	"github.com/xuri/excelize/v2"
)

type cascadeGeoRow struct {
	Province string `excel:"省"`
	City     string `excel:"市"`
	District string `excel:"区"`
}

func validationsByColumn(t *testing.T, wb *excelizex.Workbook, sheet string) map[string][]*excelize.DataValidation {
	t.Helper()
	dvs, err := wb.File().GetDataValidations(sheet)
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string][]*excelize.DataValidation)
	for _, dv := range dvs {
		start := strings.Split(dv.Sqref, ":")[0]
		col, _, err := excelize.CellNameToCoordinates(start)
		if err != nil {
			t.Fatalf("bad sqref %q: %v", dv.Sqref, err)
		}
		name, err := excelize.ColumnNumberToName(col)
		if err != nil {
			t.Fatal(err)
		}
		out[name] = append(out[name], dv)
	}

	return out
}

// Item 13: each column gets exactly one correct validation in both declaration orders.
func TestCascadeOneValidationPerColumn(t *testing.T) {
	orders := []struct {
		name  string
		apply func(b *excelizex.WriteBuilder[cascadeGeoRow]) *excelizex.WriteBuilder[cascadeGeoRow]
	}{
		{
			name: "forward",
			apply: func(b *excelizex.WriteBuilder[cascadeGeoRow]) *excelizex.WriteBuilder[cascadeGeoRow] {
				return b.Cascade("市", "省", map[string][]string{"浙江": {"杭州"}}).
					Cascade("区", "市", map[string][]string{"杭州": {"西湖"}})
			},
		},
		{
			name: "reverse",
			apply: func(b *excelizex.WriteBuilder[cascadeGeoRow]) *excelizex.WriteBuilder[cascadeGeoRow] {
				return b.Cascade("区", "市", map[string][]string{"杭州": {"西湖"}}).
					Cascade("市", "省", map[string][]string{"浙江": {"杭州"}})
			},
		},
	}
	for _, order := range orders {
		t.Run(order.name, func(t *testing.T) {
			wb := excelizex.New()
			t.Cleanup(func() { _ = wb.Close() })
			b := excelizex.Write[cascadeGeoRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{}))
			if err := order.apply(b).Template().Apply(); err != nil {
				t.Fatal(err)
			}
			n := reloadWorkbook(t, wb)
			byCol := validationsByColumn(t, n, "Sheet1")
			for _, col := range []string{"A", "B", "C"} {
				if len(byCol[col]) != 1 {
					t.Fatalf("column %s validations=%d (%+v)", col, len(byCol[col]), byCol[col])
				}
			}
			if strings.Contains(byCol["A"][0].Formula1, "INDIRECT") {
				t.Fatalf("root A should be a list: %q", byCol["A"][0].Formula1)
			}
			for _, col := range []string{"B", "C"} {
				if !strings.Contains(byCol[col][0].Formula1, "INDIRECT") {
					t.Fatalf("child %s should use INDIRECT: %q", col, byCol[col][0].Formula1)
				}
			}
		})
	}
}

func TestCascadeExplicitRootDropdownWins(t *testing.T) {
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	if err := excelizex.Write[cascadeGeoRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Dropdown("省", []string{"甲", "乙"}).
		Cascade("市", "省", map[string][]string{"浙江": {"杭州"}}).
		Template().Apply(); err != nil {
		t.Fatal(err)
	}
	n := reloadWorkbook(t, wb)
	byCol := validationsByColumn(t, n, "Sheet1")
	if len(byCol["A"]) != 1 || len(byCol["B"]) != 1 {
		t.Fatalf("A=%d B=%d", len(byCol["A"]), len(byCol["B"]))
	}
	if strings.Contains(byCol["A"][0].Formula1, "INDIRECT") {
		t.Fatalf("explicit root replaced: %q", byCol["A"][0].Formula1)
	}
	if !strings.Contains(byCol["B"][0].Formula1, "INDIRECT") {
		t.Fatalf("child formula=%q", byCol["B"][0].Formula1)
	}
	opts, err := n.File().GetRows("Sheet1_opts")
	if err != nil {
		t.Fatal(err)
	}
	if len(opts) != 1 || len(opts[0]) != 2 || opts[0][0] != "甲" || opts[0][1] != "乙" {
		t.Fatalf("options rows=%q", opts)
	}
}

type cascadeDupRow struct {
	Province string `excel:"省"`
	City     string `excel:"市"`
	Area     string `excel:"区"`
	Street   string `excel:"街"`
}

func cascadeNames(wb *excelizex.Workbook, treeSheet string) []excelize.DefinedName {
	needle := quoteSheetRef(treeSheet)
	var out []excelize.DefinedName
	for _, dn := range wb.File().GetDefinedName() {
		if dn.Name == "UserRange" {
			continue
		}
		if strings.Contains(dn.RefersTo, needle) {
			out = append(out, dn)
		}
	}
	return out
}

func quoteSheetRef(sheet string) string {
	return "'" + strings.ReplaceAll(sheet, "'", "''") + "'"
}

// Item 14: same parent values in two cascade groups get independent stable names.
func TestCascadeDuplicateParentValues(t *testing.T) {
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	apply := func(target *excelizex.Workbook, cityOpts, streetOpts []string) error {
		return excelizex.Write[cascadeDupRow](target.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Cascade("市", "省", map[string][]string{"同名": cityOpts}).
			Cascade("街", "区", map[string][]string{"同名": streetOpts}).
			Template().Apply()
	}
	if err := apply(wb, []string{"甲"}, []string{"乙"}); err != nil {
		t.Fatal(err)
	}
	if err := wb.File().SetDefinedName(&excelize.DefinedName{
		Name:     "UserRange",
		RefersTo: "'Sheet1_tree'!$A$1",
		Scope:    "Sheet1",
	}); err != nil {
		t.Fatal(err)
	}

	n := reloadWorkbook(t, wb)
	names := cascadeNames(n, "Sheet1_tree")
	if len(names) != 2 {
		t.Fatalf("cascade defined names=%+v", names)
	}
	if names[0].Name == names[1].Name {
		t.Fatalf("duplicate cascade name: %+v", names)
	}
	prefix := func(name string) string {
		i := strings.Index(name, "同名")
		if i < 0 {
			t.Fatalf("unexpected name %q", name)
		}
		return name[:i]
	}
	p0, p1 := prefix(names[0].Name), prefix(names[1].Name)
	if p0 == p1 {
		t.Fatalf("groups share name prefix: %q %q", names[0].Name, names[1].Name)
	}
	// Tree columns hold each group's children.
	if mustCell(t, n, "Sheet1_tree", "A1") != "甲" || mustCell(t, n, "Sheet1_tree", "B1") != "乙" {
		rows, _ := n.File().GetRows("Sheet1_tree")
		t.Fatalf("tree rows=%q", rows)
	}
	byCol := validationsByColumn(t, n, "Sheet1")
	for _, col := range []string{"A", "B", "C", "D"} {
		if len(byCol[col]) != 1 {
			t.Fatalf("column %s validations=%d", col, len(byCol[col]))
		}
	}
	if !strings.Contains(byCol["B"][0].Formula1, "INDIRECT") || !strings.Contains(byCol["B"][0].Formula1, p0) {
		t.Fatalf("B formula=%q want prefix %q", byCol["B"][0].Formula1, p0)
	}
	if !strings.Contains(byCol["D"][0].Formula1, "INDIRECT") || !strings.Contains(byCol["D"][0].Formula1, p1) {
		t.Fatalf("D formula=%q want prefix %q", byCol["D"][0].Formula1, p1)
	}
	if !hasDefinedName(n.File().GetDefinedName(), "UserRange") {
		t.Fatalf("UserRange removed: %v", n.File().GetDefinedName())
	}

	// Repeat Apply after reopen: names stay unique, old options cleared, user name kept.
	if err := apply(n, []string{"丙"}, []string{"丁"}); err != nil {
		t.Fatal(err)
	}
	names2 := cascadeNames(n, "Sheet1_tree")
	if len(names2) != 2 || names2[0].Name != names[0].Name || names2[1].Name != names[1].Name {
		t.Fatalf("names not stable: before=%+v after=%+v", names, names2)
	}
	if mustCell(t, n, "Sheet1_tree", "A1") != "丙" || mustCell(t, n, "Sheet1_tree", "B1") != "丁" {
		rows, _ := n.File().GetRows("Sheet1_tree")
		t.Fatalf("tree not refreshed: %q", rows)
	}
	if !hasDefinedName(n.File().GetDefinedName(), "UserRange") {
		t.Fatalf("UserRange removed after repeat: %v", n.File().GetDefinedName())
	}

	// Cleanup when cascades are removed.
	if err := excelizex.Write[cascadeDupRow](n.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Template().Apply(); err != nil {
		t.Fatal(err)
	}
	if len(cascadeNames(n, "Sheet1_tree")) != 0 {
		t.Fatalf("cascade names left: %+v", n.File().GetDefinedName())
	}
	if mustSheetExists(t, n, "Sheet1_tree") || mustSheetExists(t, n, "Sheet1_opts") {
		t.Fatal("owned companion sheets left behind")
	}
	if !hasDefinedName(n.File().GetDefinedName(), "UserRange") {
		t.Fatalf("UserRange removed on cleanup: %v", n.File().GetDefinedName())
	}
}

// Item 14: all cascade validation errors happen before target sheet mutation.
func TestCascadePreflightDoesNotMutate(t *testing.T) {
	cases := []struct {
		name  string
		apply func(b *excelizex.WriteBuilder[cascadeGeoRow]) *excelizex.WriteBuilder[cascadeGeoRow]
	}{
		{
			name: "empty tree",
			apply: func(b *excelizex.WriteBuilder[cascadeGeoRow]) *excelizex.WriteBuilder[cascadeGeoRow] {
				return b.Cascade("市", "省", map[string][]string{})
			},
		},
		{
			name: "empty options",
			apply: func(b *excelizex.WriteBuilder[cascadeGeoRow]) *excelizex.WriteBuilder[cascadeGeoRow] {
				return b.Cascade("市", "省", map[string][]string{"浙江": {}})
			},
		},
		{
			name: "unknown parent",
			apply: func(b *excelizex.WriteBuilder[cascadeGeoRow]) *excelizex.WriteBuilder[cascadeGeoRow] {
				return b.Cascade("市", "不存在", map[string][]string{"浙江": {"杭州"}})
			},
		},
		{
			name: "unknown child",
			apply: func(b *excelizex.WriteBuilder[cascadeGeoRow]) *excelizex.WriteBuilder[cascadeGeoRow] {
				return b.Cascade("不存在", "省", map[string][]string{"浙江": {"杭州"}})
			},
		},
		{
			name: "child also dropdown",
			apply: func(b *excelizex.WriteBuilder[cascadeGeoRow]) *excelizex.WriteBuilder[cascadeGeoRow] {
				return b.Dropdown("市", []string{"杭州"}).
					Cascade("市", "省", map[string][]string{"浙江": {"杭州"}})
			},
		},
		{
			name: "invalid parent name with space",
			apply: func(b *excelizex.WriteBuilder[cascadeGeoRow]) *excelizex.WriteBuilder[cascadeGeoRow] {
				return b.Cascade("市", "省", map[string][]string{"a b": {"杭州"}})
			},
		},
		{
			name: "invalid parent name cell ref",
			apply: func(b *excelizex.WriteBuilder[cascadeGeoRow]) *excelizex.WriteBuilder[cascadeGeoRow] {
				return b.Cascade("市", "省", map[string][]string{"A1": {"杭州"}})
			},
		},
		{
			name: "empty parent value",
			apply: func(b *excelizex.WriteBuilder[cascadeGeoRow]) *excelizex.WriteBuilder[cascadeGeoRow] {
				return b.Cascade("市", "省", map[string][]string{"": {"杭州"}})
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wb := excelizex.New()
			t.Cleanup(func() { _ = wb.Close() })
			if err := wb.File().SetCellStr("Sheet1", "A1", "原始数据"); err != nil {
				t.Fatal(err)
			}
			b := excelizex.Write[cascadeGeoRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{}))
			if err := tc.apply(b).Template().Apply(); err == nil {
				t.Fatal("expected preflight error")
			}
			if got := mustCell(t, wb, "Sheet1", "A1"); got != "原始数据" {
				t.Fatalf("target mutated: A1=%q", got)
			}
			if mustSheetExists(t, wb, "Sheet1_tree") || mustSheetExists(t, wb, "Sheet1_opts") {
				t.Fatal("companion sheets created despite preflight error")
			}
			if len(wb.File().GetDefinedName()) != 0 {
				t.Fatalf("defined names created: %v", wb.File().GetDefinedName())
			}
		})
	}
}

func TestCascadeRejectsExistingUnownedName(t *testing.T) {
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	if err := excelizex.Write[cascadeGeoRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Cascade("市", "省", map[string][]string{"浙江": {"杭州"}}).
		Template().Apply(); err != nil {
		t.Fatal(err)
	}
	names := cascadeNames(wb, "Sheet1_tree")
	if len(names) != 1 {
		t.Fatalf("names=%+v", names)
	}
	dn := names[0]
	if err := wb.File().DeleteDefinedName(&excelize.DefinedName{Name: dn.Name, Scope: dn.Scope}); err != nil {
		t.Fatal(err)
	}
	// Recreate the same name as a user-owned name (no ownership metadata).
	if err := wb.File().SetDefinedName(&excelize.DefinedName{
		Name:     dn.Name,
		RefersTo: dn.RefersTo,
		Scope:    dn.Scope,
	}); err != nil {
		t.Fatal(err)
	}
	if err := wb.File().SetCellStr("Sheet1", "A1", "原始数据"); err != nil {
		t.Fatal(err)
	}
	err := excelizex.Write[cascadeGeoRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Cascade("市", "省", map[string][]string{"浙江": {"杭州"}}).
		Template().Apply()
	if err == nil {
		t.Fatal("expected existing-name conflict")
	}
	if got := mustCell(t, wb, "Sheet1", "A1"); got != "原始数据" {
		t.Fatalf("target mutated: A1=%q", got)
	}
	if !hasDefinedName(wb.File().GetDefinedName(), dn.Name) {
		t.Fatalf("user name removed: %v", wb.File().GetDefinedName())
	}
}

func TestCascadeRepeatApplyChangesChild(t *testing.T) {
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	if err := excelizex.Write[cascadeGeoRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Cascade("市", "省", map[string][]string{"浙江": {"杭州"}}).
		Template().Apply(); err != nil {
		t.Fatal(err)
	}
	if err := excelizex.Write[cascadeGeoRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Cascade("区", "省", map[string][]string{"浙江": {"宁波"}}).
		Template().Apply(); err != nil {
		t.Fatal(err)
	}
	if names := cascadeNames(wb, "Sheet1_tree"); len(names) != 1 {
		t.Fatalf("leftover names=%+v", names)
	}
	if got := mustCell(t, wb, "Sheet1_tree", "A1"); got != "宁波" {
		t.Fatalf("tree A1=%q", got)
	}
	byCol := validationsByColumn(t, wb, "Sheet1")
	if len(byCol["B"]) != 0 || len(byCol["C"]) != 1 || !strings.Contains(byCol["C"][0].Formula1, "INDIRECT") {
		t.Fatalf("validations B=%d C=%+v", len(byCol["B"]), byCol["C"])
	}
}

func TestCascadeNameScopedPerSheet(t *testing.T) {
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	for _, s := range []string{"甲", "乙"} {
		if err := excelizex.Write[cascadeGeoRow](wb.Sheet(s).WithLayout(layout.HeaderData{})).
			Cascade("市", "省", map[string][]string{"浙江": {"杭州"}}).
			Template().Apply(); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	n := reloadWorkbook(t, wb)
	names := n.File().GetDefinedName()
	byScope := map[string]excelize.DefinedName{}
	for _, dn := range names {
		if strings.Contains(dn.RefersTo, "_tree'!") {
			byScope[dn.Scope] = dn
		}
	}
	if len(byScope) != 2 || byScope["甲"].Name != "excelizex_c1_浙江" || byScope["乙"].Name != "excelizex_c1_浙江" {
		t.Fatalf("scoped names=%+v", names)
	}
	if !strings.Contains(byScope["甲"].RefersTo, "'甲_tree'!") || !strings.Contains(byScope["乙"].RefersTo, "'乙_tree'!") {
		t.Fatalf("refs=%+v", byScope)
	}
	optsA, err := n.File().GetSheetProps("甲_opts")
	if err != nil {
		t.Fatal(err)
	}
	optsB, err := n.File().GetSheetProps("乙_opts")
	if err != nil {
		t.Fatal(err)
	}
	if optsA.CodeName == nil || optsB.CodeName == nil || *optsA.CodeName == *optsB.CodeName {
		t.Fatalf("codeNames=%v,%v", optsA.CodeName, optsB.CodeName)
	}
	for _, s := range []string{"甲", "乙"} {
		byCol := validationsByColumn(t, n, s)
		if len(byCol["A"]) != 1 || len(byCol["B"]) != 1 || !strings.Contains(byCol["B"][0].Formula1, "INDIRECT") {
			t.Fatalf("%s validations=%+v", s, byCol)
		}
	}
}

func TestCascadeCleanupChecksScopeNameAndOwner(t *testing.T) {
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	if err := excelizex.Write[cascadeGeoRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Cascade("市", "省", map[string][]string{"浙江": {"杭州"}}).
		Template().Apply(); err != nil {
		t.Fatal(err)
	}
	owned := cascadeNames(wb, "Sheet1_tree")
	if len(owned) != 1 {
		t.Fatalf("owned=%+v", owned)
	}
	if _, err := wb.File().NewSheet("Other"); err != nil {
		t.Fatal(err)
	}
	// Copy ownership comment but change scope/name/reference: it is a user name.
	other := owned[0]
	other.Name = "UserRange"
	other.Scope = "Other"
	other.RefersTo = "'Other'!$A$1"
	if err := wb.File().SetDefinedName(&other); err != nil {
		t.Fatal(err)
	}
	// Same scope but renamed: still a user name and must be kept.
	sameSheet := owned[0]
	sameSheet.Name = "UserRangeSameSheet"
	sameSheet.RefersTo = "'Sheet1'!$A$1"
	if err := wb.File().SetDefinedName(&sameSheet); err != nil {
		t.Fatal(err)
	}
	if err := excelizex.Write[cascadeGeoRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Template().Apply(); err != nil {
		t.Fatal(err)
	}
	names := wb.File().GetDefinedName()
	for _, want := range []string{"UserRange", "UserRangeSameSheet"} {
		if !hasDefinedName(names, want) {
			t.Fatalf("lost user name %q: %v", want, names)
		}
	}
	for _, dn := range names {
		if dn.Scope == "Sheet1" && dn.Name == owned[0].Name {
			t.Fatalf("owned cascade name left behind: %v", names)
		}
	}
}

func TestCascadeCaseInsensitiveConflicts(t *testing.T) {
	t.Run("existing target scope clash", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := wb.File().SetDefinedName(&excelize.DefinedName{
			Name: "EXCELIZEX_C1_浙江", RefersTo: "'Sheet1'!$A$1", Scope: "Sheet1",
		}); err != nil {
			t.Fatal(err)
		}
		if err := wb.File().SetCellStr("Sheet1", "A1", "original"); err != nil {
			t.Fatal(err)
		}
		err := excelizex.Write[cascadeGeoRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Cascade("市", "省", map[string][]string{"浙江": {"杭州"}}).
			Template().Apply()
		if err == nil {
			t.Fatal("expected case-insensitive conflict")
		}
		if got := mustCell(t, wb, "Sheet1", "A1"); got != "original" {
			t.Fatalf("target mutated: A1=%q", got)
		}
		if !hasDefinedName(wb.File().GetDefinedName(), "EXCELIZEX_C1_浙江") {
			t.Fatalf("user name removed: %v", wb.File().GetDefinedName())
		}
		if mustSheetExists(t, wb, "Sheet1_tree") || mustSheetExists(t, wb, "Sheet1_opts") {
			t.Fatal("companion sheets created on preflight error")
		}
	})
	t.Run("workbook scope clash", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := wb.File().SetDefinedName(&excelize.DefinedName{
			Name: "EXCELIZEX_C1_浙江", RefersTo: "'Sheet1'!$A$1", Scope: "Workbook",
		}); err != nil {
			t.Fatal(err)
		}
		if err := wb.File().SetCellStr("Sheet1", "A1", "original"); err != nil {
			t.Fatal(err)
		}
		err := excelizex.Write[cascadeGeoRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Cascade("市", "省", map[string][]string{"浙江": {"杭州"}}).
			Template().Apply()
		if err == nil || mustCell(t, wb, "Sheet1", "A1") != "original" {
			t.Fatalf("err=%v A1=%q", err, mustCell(t, wb, "Sheet1", "A1"))
		}
	})
	t.Run("other sheet scope isolated", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if _, err := wb.File().NewSheet("Other"); err != nil {
			t.Fatal(err)
		}
		if err := wb.File().SetDefinedName(&excelize.DefinedName{
			Name: "EXCELIZEX_C1_浙江", RefersTo: "'Other'!$A$1", Scope: "Other",
		}); err != nil {
			t.Fatal(err)
		}
		if err := excelizex.Write[cascadeGeoRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Cascade("市", "省", map[string][]string{"浙江": {"杭州"}}).
			Template().Apply(); err != nil {
			t.Fatal(err)
		}
		if !hasDefinedName(wb.File().GetDefinedName(), "EXCELIZEX_C1_浙江") {
			t.Fatalf("other sheet name lost: %v", wb.File().GetDefinedName())
		}
	})
	t.Run("same batch case pair", func(t *testing.T) {
		wb := excelizex.New()
		t.Cleanup(func() { _ = wb.Close() })
		if err := wb.File().SetCellStr("Sheet1", "A1", "original"); err != nil {
			t.Fatal(err)
		}
		err := excelizex.Write[cascadeGeoRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
			Cascade("市", "省", map[string][]string{"East": {"甲"}, "EAST": {"乙"}}).
			Template().Apply()
		if err == nil {
			t.Fatal("expected case-only batch duplicate error")
		}
		if got := mustCell(t, wb, "Sheet1", "A1"); got != "original" {
			t.Fatalf("target mutated: A1=%q", got)
		}
		if len(wb.File().GetDefinedName()) != 0 || mustSheetExists(t, wb, "Sheet1_tree") {
			t.Fatal("cascade objects created on preflight error")
		}
	})
}

func TestCascadeCodeNameLegalAndReopenCleanup(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%v", stream), func(t *testing.T) {
			wb := excelizex.New()
			t.Cleanup(func() { _ = wb.Close() })
			b := excelizex.Write[cascadeGeoRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
				Cascade("市", "省", map[string][]string{"浙江": {"杭州"}})
			if stream {
				if err := b.Stream(func(yield func(cascadeGeoRow) error) error {
					return yield(cascadeGeoRow{Province: "浙江", City: "杭州"})
				}).Apply(); err != nil {
					t.Fatal(err)
				}
			} else if err := b.Rows(cascadeGeoRow{Province: "浙江", City: "杭州"}).Apply(); err != nil {
				t.Fatal(err)
			}
			n := reloadWorkbook(t, wb)
			seen := map[string]bool{}
			for _, sheet := range []string{"Sheet1_opts", "Sheet1_tree"} {
				props, err := n.File().GetSheetProps(sheet)
				if err != nil {
					t.Fatal(err)
				}
				if props.CodeName == nil {
					t.Fatalf("%s missing codeName", sheet)
				}
				cn := *props.CodeName
				if len([]rune(cn)) > 31 || strings.Contains(cn, ":") {
					t.Fatalf("%s invalid codeName=%q", sheet, cn)
				}
				for i, r := range cn {
					if !(r == '_' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (i > 0 && r >= '0' && r <= '9')) {
						t.Fatalf("%s codeName=%q has invalid rune %q", sheet, cn, r)
					}
				}
				if seen[cn] {
					t.Fatalf("duplicate codeName %q", cn)
				}
				seen[cn] = true
			}
			if err := excelizex.Write[cascadeGeoRow](n.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
				Template().Apply(); err != nil {
				t.Fatal(err)
			}
			if mustSheetExists(t, n, "Sheet1_opts") || mustSheetExists(t, n, "Sheet1_tree") {
				t.Fatal("owned companion sheets not cleaned after reopen")
			}
			if len(n.File().GetDefinedName()) != 0 {
				t.Fatalf("cascade names left after reopen cleanup: %v", n.File().GetDefinedName())
			}
		})
	}
}

// Keep end-to-end reading of cascade-written tree values working after reopen.
func TestCascadeTemplateReopensAndReads(t *testing.T) {
	wb := excelizex.New()
	t.Cleanup(func() { _ = wb.Close() })
	if err := excelizex.Write[cascadeGeoRow](wb.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Cascade("市", "省", map[string][]string{"浙江": {"杭州"}}).
		Template().Apply(); err != nil {
		t.Fatal(err)
	}
	if err := wb.File().SetSheetRow("Sheet1", "A2", &[]string{"浙江", "杭州", ""}); err != nil {
		t.Fatal(err)
	}
	n := reloadWorkbook(t, wb)
	rows, res, err := excelizex.Read[cascadeGeoRow](n.Sheet("Sheet1").WithLayout(layout.HeaderData{})).
		Collect(context.Background())
	if err != nil || res.HasErrors() || len(rows) != 1 || rows[0].City != "杭州" {
		t.Fatalf("rows=%+v errors=%v err=%v", rows, res.Errors(), err)
	}
}
