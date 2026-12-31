package bind_test

import (
	"strings"
	"testing"

	"github.com/cyclonevox/excelizex/bind"
	"github.com/cyclonevox/excelizex/schema"
)

type regLeft struct {
	Code string `excel:"左"`
}

type regRight struct {
	Code string `excel:"右"`
}

type regBoth struct {
	regLeft
	regRight
}

type regShadow struct {
	regLeft
	Code string `excel:"右"`
}

func TestBindExportEmbeddedPaths(t *testing.T) {
	sc, err := schema.New(regBoth{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := bind.MatchColumns(sc, map[int]string{0: "左", 1: "右"})
	if err != nil {
		t.Fatal(err)
	}
	want := regBoth{regLeft: regLeft{Code: "L"}, regRight: regRight{Code: "R"}}
	got, err := bind.BindRow[regBoth](m, []string{"L", "R"})
	if err != nil || got != want {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	cells, err := bind.ExportRow(sc, want)
	if err != nil || len(cells) != 2 || cells[0] != "L" || cells[1] != "R" {
		t.Fatalf("cells=%v err=%v", cells, err)
	}

	sc2, err := schema.New(regShadow{})
	if err != nil {
		t.Fatal(err)
	}
	m2, err := bind.MatchColumns(sc2, map[int]string{0: "左", 1: "右"})
	if err != nil {
		t.Fatal(err)
	}
	want2 := regShadow{regLeft: regLeft{Code: "L"}, Code: "R"}
	got2, err := bind.BindRow[regShadow](m2, []string{"L", "R"})
	if err != nil || got2 != want2 {
		t.Fatalf("got=%+v err=%v", got2, err)
	}
	cells2, err := bind.ExportRow(sc2, want2)
	if err != nil || len(cells2) != 2 || cells2[0] != "L" || cells2[1] != "R" {
		t.Fatalf("cells=%v err=%v", cells2, err)
	}
}

func TestExportNilInlinePointerReadOnly(t *testing.T) {
	type child struct {
		City string `excel:"城市"`
	}
	type row struct {
		Name  string `excel:"姓名"`
		Child *child `excel:",inline"`
	}
	sc, err := schema.New(row{})
	if err != nil {
		t.Fatal(err)
	}
	val := row{Name: "甲"}
	cells, err := bind.ExportRow(sc, val)
	if err != nil || len(cells) != 2 || cells[0] != "甲" || cells[1] != "" {
		t.Fatalf("value cells=%v err=%v", cells, err)
	}
	if val.Child != nil {
		t.Fatalf("value export allocated: %+v", val.Child)
	}
	ptr := &val
	cells, err = bind.ExportRow(sc, ptr)
	if err != nil || len(cells) != 2 || cells[0] != "甲" || cells[1] != "" {
		t.Fatalf("pointer cells=%v err=%v", cells, err)
	}
	if val.Child != nil {
		t.Fatalf("pointer export allocated: %+v", val.Child)
	}
	// Import still allocates on demand.
	m, err := bind.MatchColumns(sc, map[int]string{0: "姓名", 1: "城市"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := bind.BindRow[row](m, []string{"甲", "北京"})
	if err != nil || got.Child == nil || got.Child.City != "北京" {
		t.Fatalf("import got=%+v err=%v", got, err)
	}
}

type namedExtra map[string]string

func TestNamedMapExtendBindExport(t *testing.T) {
	type row struct {
		Name  string     `excel:"姓名"`
		Extra namedExtra `excel:",extend"`
	}
	sc, err := schema.New(row{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := bind.MatchColumns(sc, map[int]string{0: "姓名", 1: "语文", 2: "数学"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := bind.BindRow[row](m, []string{"甲", "90", "80"})
	if err != nil || got.Extra["语文"] != "90" || got.Extra["数学"] != "80" {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	ext, err := bind.ExtendMap(sc, got)
	if err != nil || ext["数学"] != "80" {
		t.Fatalf("ext=%v err=%v", ext, err)
	}
	cells, err := bind.ExportRow(sc, row{Name: "乙", Extra: namedExtra{"语文": "70"}}, "语文", "数学")
	if err != nil || len(cells) != 3 || cells[1] != "70" || cells[2] != "" {
		t.Fatalf("cells=%v err=%v", cells, err)
	}
	nilExt, err := bind.ExtendMap(sc, row{Name: "丙"})
	if err != nil || nilExt != nil {
		t.Fatalf("nil ext=%v err=%v", nilExt, err)
	}
}

func TestNamedMapPointerExtendBindExport(t *testing.T) {
	type key string
	type val string
	type extra map[key]val
	type row struct {
		Name  string `excel:"姓名"`
		Extra *extra `excel:",extend"`
	}
	sc, err := schema.New(row{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := bind.MatchColumns(sc, map[int]string{0: "姓名", 1: "语文"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := bind.BindRow[row](m, []string{"甲", "90"})
	if err != nil || got.Extra == nil || (*got.Extra)["语文"] != "90" {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	ext, err := bind.ExtendMap(sc, got)
	if err != nil || ext["语文"] != "90" {
		t.Fatalf("ext=%v err=%v", ext, err)
	}
	e := extra{"语文": "80"}
	cells, err := bind.ExportRow(sc, row{Name: "乙", Extra: &e}, "语文")
	if err != nil || len(cells) != 2 || cells[1] != "80" {
		t.Fatalf("cells=%v err=%v", cells, err)
	}
}

type hookedEmbeddedRow struct {
	regLeft
	Grade int `excel:"等级"`
}

func (r *hookedEmbeddedRow) ExcelGrade(raw string) error {
	if raw == "A" {
		r.Grade = 1
	}
	return nil
}

func (r *hookedEmbeddedRow) ExcelExportGrade() (string, error) {
	if r.Grade == 1 {
		return "A", nil
	}
	return "", nil
}

func TestBindEmbeddedHookPriority(t *testing.T) {
	sc, err := schema.New(hookedEmbeddedRow{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := bind.MatchColumns(sc, map[int]string{0: "左", 1: "等级"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := bind.BindRow[hookedEmbeddedRow](m, []string{"L", "A"})
	if err != nil || got.Code != "L" || got.Grade != 1 {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	cells, err := bind.ExportRow(sc, got)
	if err != nil || len(cells) != 2 || cells[0] != "L" || cells[1] != "A" {
		t.Fatalf("cells=%v err=%v", cells, err)
	}
}

type RegEmbedBase struct {
	City string `excel:"城市"`
}

func TestAnonymousPointerEmbedContract(t *testing.T) {
	type exportedRow struct {
		*RegEmbedBase
		Name string `excel:"姓名"`
	}
	sc, err := schema.New(exportedRow{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := bind.MatchColumns(sc, map[int]string{0: "姓名", 1: "城市"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := bind.BindRow[exportedRow](m, []string{"甲", "北京"})
	if err != nil {
		t.Fatalf("bind exported pointer embed: %v", err)
	}
	if got.RegEmbedBase == nil || got.City != "北京" || got.Name != "甲" {
		t.Fatalf("got=%+v", got)
	}
	cells, err := bind.ExportRow(sc, got)
	if err != nil || len(cells) != 2 || cells[0] != "北京" || cells[1] != "甲" {
		t.Fatalf("cells=%v err=%v", cells, err)
	}

	type inner struct {
		City string `excel:"城市"`
	}
	type unexportedRow struct {
		*inner
		Name string `excel:"姓名"`
	}
	if _, err := schema.New(unexportedRow{}); err == nil || !strings.Contains(err.Error(), "unexported anonymous pointer") {
		t.Fatalf("expected schema rejection, got %v", err)
	}

	// Even a hand-built schema must fail clearly instead of panicking when the
	// unexported embedded pointer cannot be allocated.
	manual := schema.Schema{Columns: []schema.Column{{Header: "城市", FieldPath: "inner.City"}}}
	manualMapping, err := bind.MatchColumns(manual, map[int]string{0: "城市"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bind.BindRow[unexportedRow](manualMapping, []string{"北京"}); err == nil ||
		!strings.Contains(err.Error(), "cannot allocate nil pointer") {
		t.Fatalf("expected clear bind allocation error, got %v", err)
	}
}
