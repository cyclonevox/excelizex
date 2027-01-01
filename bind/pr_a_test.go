package bind_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/cyclonevox/excelizex/bind"
	"github.com/cyclonevox/excelizex/schema"
)

// BindSelfDirectRow is a legal self-referential anonymous pointer embed whose
// schema skips the recursive pointer via excel:"-". Hook scanning must not
// recurse into *BindSelfDirectRow forever.
type BindSelfDirectRow struct {
	*BindSelfDirectRow `excel:"-"`
	Name               string `excel:"名"`
}

func (r *BindSelfDirectRow) ExcelName(raw string) error {
	r.Name = "direct:" + raw

	return nil
}

func (r *BindSelfDirectRow) ExcelExportName() (string, error) {
	return "exp:" + r.Name, nil
}

type BindCycleHook struct {
	Grade int `excel:"等级"`
}

func (h *BindCycleHook) ExcelGrade(raw string) error {
	switch raw {
	case "A":
		h.Grade = 1
	case "B":
		h.Grade = 2
	default:
		return fmt.Errorf("bad grade %q", raw)
	}

	return nil
}

func (h *BindCycleHook) ExcelExportGrade() (string, error) {
	switch h.Grade {
	case 1:
		return "A", nil
	case 2:
		return "B", nil
	default:
		return "", nil
	}
}

// BindSelfEmbedCycleRow combines a promoted hook with a self-referential
// anonymous pointer. findMethodProviderPath must skip the cycle while still
// resolving ExcelGrade through *BindCycleHook.
type BindSelfEmbedCycleRow struct {
	*BindCycleHook
	*BindSelfEmbedCycleRow `excel:"-"`
}

func TestBindHookSelfReferenceCycle(t *testing.T) {
	t.Run("direct hook import and export", func(t *testing.T) {
		sc, err := schema.New(BindSelfDirectRow{})
		if err != nil {
			t.Fatal(err)
		}
		m, err := bind.MatchColumns(sc, map[int]string{0: "名"})
		if err != nil {
			t.Fatal(err)
		}
		row, err := bind.BindRow[BindSelfDirectRow](m, []string{"x"})
		if err != nil {
			t.Fatal(err)
		}
		if row.BindSelfDirectRow != nil {
			t.Fatalf("self-referential embed should not be allocated: %+v", row.BindSelfDirectRow)
		}
		if row.Name != "direct:x" {
			t.Fatalf("Name=%q", row.Name)
		}
		cells, err := bind.ExportRow(sc, row)
		if err != nil || len(cells) != 1 || cells[0] != "exp:direct:x" {
			t.Fatalf("cells=%v err=%v", cells, err)
		}
	})

	t.Run("promoted hook with self embed", func(t *testing.T) {
		sc, err := schema.New(BindSelfEmbedCycleRow{})
		if err != nil {
			t.Fatal(err)
		}
		m, err := bind.MatchColumns(sc, map[int]string{0: "等级"})
		if err != nil {
			t.Fatal(err)
		}
		row, err := bind.BindRow[BindSelfEmbedCycleRow](m, []string{"A"})
		if err != nil {
			t.Fatal(err)
		}
		if row.BindCycleHook == nil || row.Grade != 1 {
			t.Fatalf("row=%+v hook=%+v", row, row.BindCycleHook)
		}
		if row.BindSelfEmbedCycleRow != nil {
			t.Fatalf("self-referential embed should not be allocated: %+v", row.BindSelfEmbedCycleRow)
		}
		cells, err := bind.ExportRow(sc, BindSelfEmbedCycleRow{BindCycleHook: &BindCycleHook{Grade: 2}})
		if err != nil || len(cells) != 1 || cells[0] != "B" {
			t.Fatalf("cells=%v err=%v", cells, err)
		}
		cells, err = bind.ExportRow(sc, BindSelfEmbedCycleRow{})
		if err != nil || len(cells) != 1 || cells[0] != "" {
			t.Fatalf("nil embed cells=%v err=%v", cells, err)
		}
	})
}

type BindMutualHookA struct {
	*BindMutualHookB `excel:"-"`
	*BindCycleHook
}

type BindMutualHookB struct {
	*BindMutualHookA `excel:"-"`
}

func TestBindHookMutualReferenceCycle(t *testing.T) {
	sc, err := schema.New(BindMutualHookA{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := bind.MatchColumns(sc, map[int]string{0: "等级"})
	if err != nil {
		t.Fatal(err)
	}
	row, err := bind.BindRow[BindMutualHookA](m, []string{"A"})
	if err != nil {
		t.Fatal(err)
	}
	if row.BindCycleHook == nil || row.Grade != 1 {
		t.Fatalf("row=%+v hook=%+v", row, row.BindCycleHook)
	}
	if row.BindMutualHookB == nil {
		t.Fatal("first hop of mutual embed should be initialized")
	}
	if row.BindMutualHookB.BindMutualHookA != nil {
		t.Fatalf("cyclic back-edge should not be allocated: %+v", row.BindMutualHookB.BindMutualHookA)
	}
}

type BindDiamondHook struct {
	Grade int `excel:"等级"`
}

func (h *BindDiamondHook) ExcelGrade(raw string) error {
	if raw != "A" {
		return fmt.Errorf("bad grade %q", raw)
	}
	h.Grade = 1

	return nil
}

func (h *BindDiamondHook) ExcelExportGrade() (string, error) {
	if h.Grade == 1 {
		return "A", nil
	}

	return "", nil
}

// Import diamond: BindDiamondImportRow embeds BindDiamondHook directly and via
// BindDiamondWrap -> BindDiamondLong. The direct path is shallower, and the
// preparer must revisit the shared hook pointer through the second branch.
type BindDiamondLong struct {
	*BindDiamondHook
}

type BindDiamondWrap struct {
	*BindDiamondLong
}

type BindDiamondImportRow struct {
	*BindDiamondWrap
	*BindDiamondHook
}

// Export diamond: the same base type is reachable through a deeper left branch
// and a shallower right branch. Backtracking must let the right branch win;
// otherwise the hook path would point through the nil left branch.
type BindDiamondBase struct {
	*BindDiamondMid
}

type BindDiamondMid struct {
	*BindDiamondHook
}

type BindDiamondDeep struct {
	*BindDiamondBase
}

type BindDiamondLeft struct {
	*BindDiamondDeep
}

type BindDiamondRight struct {
	*BindDiamondBase
}

type BindDiamondExportRow struct {
	*BindDiamondLeft
	*BindDiamondRight
}

func TestHookPlanDiamondEmbedding(t *testing.T) {
	t.Run("import traverses sibling branches", func(t *testing.T) {
		sc := schema.Schema{Columns: []schema.Column{
			{Header: "等级", FieldPath: "BindDiamondHook.Grade"},
		}}
		m, err := bind.MatchColumns(sc, map[int]string{0: "等级"})
		if err != nil {
			t.Fatal(err)
		}
		row, err := bind.BindRow[BindDiamondImportRow](m, []string{"A"})
		if err != nil {
			t.Fatal(err)
		}
		if row.BindDiamondHook == nil || row.Grade != 1 {
			t.Fatalf("row=%+v hook=%+v", row, row.BindDiamondHook)
		}
		if row.BindDiamondWrap == nil || row.BindDiamondWrap.BindDiamondLong == nil ||
			row.BindDiamondWrap.BindDiamondLong.BindDiamondHook == nil {
			t.Fatalf("deeper branch was not initialized: %+v", row.BindDiamondWrap)
		}
	})

	t.Run("export picks shallowest provider path", func(t *testing.T) {
		sc := schema.Schema{Columns: []schema.Column{
			{Header: "等级", FieldPath: "BindDiamondHook.Grade"},
		}}
		row := BindDiamondExportRow{
			BindDiamondRight: &BindDiamondRight{
				BindDiamondBase: &BindDiamondBase{
					BindDiamondMid: &BindDiamondMid{BindDiamondHook: &BindDiamondHook{Grade: 1}},
				},
			},
		}
		cells, err := bind.ExportRow(sc, row)
		if err != nil || len(cells) != 1 || cells[0] != "A" {
			t.Fatalf("cells=%v err=%v", cells, err)
		}
	})
}

func TestBindRowRejectsNonStructTypes(t *testing.T) {
	m := bind.Mapping{Entries: []bind.Entry{{ColIndex: 0, Column: schema.Column{Header: "名", FieldPath: "Name"}}}}
	t.Run("any", func(t *testing.T) {
		_, err := bind.BindRow[any](m, []string{"x"})
		if err == nil || !strings.Contains(err.Error(), "expected struct") {
			t.Fatalf("err=%v", err)
		}
	})
	t.Run("int", func(t *testing.T) {
		_, err := bind.BindRow[int](m, []string{"1"})
		if err == nil || !strings.Contains(err.Error(), "expected struct") {
			t.Fatalf("err=%v", err)
		}
	})
	t.Run("pointer to int", func(t *testing.T) {
		_, err := bind.BindRow[*int](m, []string{"1"})
		if err == nil || !strings.Contains(err.Error(), "expected struct") {
			t.Fatalf("err=%v", err)
		}
	})
	t.Run("pointer to struct still works", func(t *testing.T) {
		type row struct {
			Name string `excel:"名"`
		}
		sc, err := schema.New(row{})
		if err != nil {
			t.Fatal(err)
		}
		mapping, err := bind.MatchColumns(sc, map[int]string{0: "名"})
		if err != nil {
			t.Fatal(err)
		}
		got, err := bind.BindRow[*row](mapping, []string{"x"})
		if err != nil || got == nil || got.Name != "x" {
			t.Fatalf("got=%+v err=%v", got, err)
		}
	})
}
