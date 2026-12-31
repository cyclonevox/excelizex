package bind_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/cyclonevox/excelizex/bind"
	"github.com/cyclonevox/excelizex/schema"
)

type excelGradeRow struct {
	Name  string `excel:"姓名"`
	Grade int    `excel:"年级"`
}

func (r *excelGradeRow) ExcelGrade(raw string) error {
	switch raw {
	case "A":
		r.Grade = 1
		return nil
	case "B":
		r.Grade = 2
		return nil
	case "":
		r.Grade = 0
		return nil
	default:
		return fmt.Errorf("unknown grade %q", raw)
	}
}

func (r *excelGradeRow) ExcelExportGrade() (string, error) {
	switch r.Grade {
	case 1:
		return "A", nil
	case 2:
		return "B", nil
	case 0:
		return "", nil
	default:
		return "", fmt.Errorf("unknown grade %d", r.Grade)
	}
}

type excelCatchAllRow struct {
	Name  string `excel:"姓名"`
	Level int    `excel:"等级"`
	Note  string `excel:"备注"`
}

func (r *excelCatchAllRow) ExcelField(header, raw string) (bool, error) {
	switch header {
	case "等级":
		switch raw {
		case "高":
			r.Level = 3
			return true, nil
		case "低":
			r.Level = 1
			return true, nil
		default:
			return true, fmt.Errorf("bad level %q", raw)
		}
	default:
		return false, nil
	}
}

func (r *excelCatchAllRow) ExcelExportField(header string) (string, bool, error) {
	if header != "等级" {
		return "", false, nil
	}
	switch r.Level {
	case 3:
		return "高", true, nil
	case 1:
		return "低", true, nil
	default:
		return "", true, fmt.Errorf("bad level %d", r.Level)
	}
}

func TestExcelImportPlanCached(t *testing.T) {
	sc, err := schema.New(excelGradeRow{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := bind.MatchColumns(sc, map[int]string{0: "姓名", 1: "年级"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, err := bind.BindRow[excelGradeRow](m, []string{"张三", "A"}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBindExcelFieldMethod(t *testing.T) {
	sc, err := schema.New(excelGradeRow{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := bind.MatchColumns(sc, map[int]string{0: "姓名", 1: "年级"})
	if err != nil {
		t.Fatal(err)
	}
	row, err := bind.BindRow[excelGradeRow](m, []string{"张三", "A"})
	if err != nil {
		t.Fatal(err)
	}
	if row.Name != "张三" || row.Grade != 1 {
		t.Fatalf("row: %+v", row)
	}
}

func TestBindExcelFieldCatchAll(t *testing.T) {
	sc, err := schema.New(excelCatchAllRow{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := bind.MatchColumns(sc, map[int]string{0: "姓名", 1: "等级", 2: "备注"})
	if err != nil {
		t.Fatal(err)
	}
	row, err := bind.BindRow[excelCatchAllRow](m, []string{"李四", "高", "ok"})
	if err != nil {
		t.Fatal(err)
	}
	if row.Name != "李四" || row.Level != 3 || row.Note != "ok" {
		t.Fatalf("row: %+v", row)
	}
}

func TestExportExcelMethod(t *testing.T) {
	sc, err := schema.New(excelGradeRow{})
	if err != nil {
		t.Fatal(err)
	}
	cells, err := bind.ExportRow(sc, excelGradeRow{Name: "张三", Grade: 2})
	if err != nil {
		t.Fatal(err)
	}
	if cells[0] != "张三" || cells[1] != "B" {
		t.Fatalf("cells: %v", cells)
	}
}

func TestExportExcelCatchAll(t *testing.T) {
	sc, err := schema.New(excelCatchAllRow{})
	if err != nil {
		t.Fatal(err)
	}
	cells, err := bind.ExportRow(sc, excelCatchAllRow{Name: "王五", Level: 1, Note: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if cells[0] != "王五" || cells[1] != "低" || cells[2] != "x" {
		t.Fatalf("cells: %v", cells)
	}
}

type ExcelHookBase struct {
	Grade int `excel:"等级"`
	Level int `excel:"级别"`
}

func (b *ExcelHookBase) ExcelGrade(raw string) error {
	switch raw {
	case "A":
		b.Grade = 1
	case "B":
		b.Grade = 2
	case "":
		b.Grade = 0
	default:
		return fmt.Errorf("unknown grade %q", raw)
	}

	return nil
}

func (b *ExcelHookBase) ExcelExportGrade() (string, error) {
	switch b.Grade {
	case 1:
		return "A", nil
	case 2:
		return "B", nil
	case 0:
		return "", nil
	default:
		return "", fmt.Errorf("unknown grade %d", b.Grade)
	}
}

func (b *ExcelHookBase) ExcelField(header, raw string) (bool, error) {
	if header != "级别" {
		return false, nil
	}
	switch raw {
	case "高":
		b.Level = 3
	case "低":
		b.Level = 1
	default:
		return true, fmt.Errorf("bad level %q", raw)
	}

	return true, nil
}

func (b *ExcelHookBase) ExcelExportField(header string) (string, bool, error) {
	if header != "级别" {
		return "", false, nil
	}
	switch b.Level {
	case 3:
		return "高", true, nil
	case 1:
		return "低", true, nil
	default:
		return "", true, fmt.Errorf("bad level %d", b.Level)
	}
}

type excelHookRow struct {
	*ExcelHookBase
	Name string `excel:"姓名"`
}

func TestNilEmbeddedPointerExcelHooksImportAndExport(t *testing.T) {
	sc, err := schema.New(excelHookRow{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := bind.MatchColumns(sc, map[int]string{0: "等级", 1: "级别", 2: "姓名"})
	if err != nil {
		t.Fatal(err)
	}
	row, err := bind.BindRow[excelHookRow](m, []string{"A", "高", "张三"})
	if err != nil {
		t.Fatal(err)
	}
	if row.ExcelHookBase == nil {
		t.Fatal("nil embedded hook receiver was not initialized")
	}
	if row.Grade != 1 || row.Level != 3 || row.Name != "张三" {
		t.Fatalf("row: %+v base=%+v", row, row.ExcelHookBase)
	}
	cells, err := bind.ExportRow(sc, row)
	if err != nil {
		t.Fatal(err)
	}
	if len(cells) != 3 || cells[0] != "A" || cells[1] != "高" || cells[2] != "张三" {
		t.Fatalf("cells: %v", cells)
	}

	nilRow := excelHookRow{Name: "甲"}
	cells, err = bind.ExportRow(sc, nilRow)
	if err != nil {
		t.Fatalf("nil embedded export returned error: %v", err)
	}
	if len(cells) != 3 || cells[0] != "" || cells[1] != "" || cells[2] != "甲" {
		t.Fatalf("nil embedded cells: %v", cells)
	}
	if nilRow.ExcelHookBase != nil {
		t.Fatalf("export allocated nil embedded hook receiver: %+v", nilRow.ExcelHookBase)
	}
}

type OptionalExportHook struct {
	Note string `excel:"备注"`
}

func (o *OptionalExportHook) ExcelNote(raw string) error {
	o.Note = raw

	return nil
}

func (o *OptionalExportHook) ExcelExportNote() (string, error) {
	return o.Note, nil
}

type ownHookRow struct {
	*OptionalExportHook
	Grade int    `excel:"等级"`
	Name  string `excel:"姓名"`
}

func (r *ownHookRow) ExcelGrade(raw string) error {
	switch raw {
	case "A":
		r.Grade = 1
	case "B":
		r.Grade = 2
	default:
		return fmt.Errorf("unknown grade %q", raw)
	}

	return nil
}

func (r *ownHookRow) ExcelExportGrade() (string, error) {
	switch r.Grade {
	case 1:
		return "A", nil
	case 2:
		return "B", nil
	default:
		return "", nil
	}
}

type ShadowOptionalHook struct{}

func (*ShadowOptionalHook) ExcelGrade(string) error {
	return fmt.Errorf("optional shadow hook should not be called")
}

func (*ShadowOptionalHook) ExcelExportGrade() (string, error) {
	return "OPTIONAL", nil
}

type directShadowHookRow struct {
	*ShadowOptionalHook
	Grade int `excel:"等级"`
}

func (r *directShadowHookRow) ExcelGrade(raw string) error {
	if raw == "A" {
		r.Grade = 1
		return nil
	}

	return fmt.Errorf("unknown grade %q", raw)
}

func (r *directShadowHookRow) ExcelExportGrade() (string, error) {
	if r.Grade == 1 {
		return "DIRECT", nil
	}

	return "", nil
}

type ActiveExcelHook struct {
	Level int `excel:"级别"`
}

func (a *ActiveExcelHook) ExcelLevel(raw string) error {
	if raw == "高" {
		a.Level = 3
	}

	return nil
}

func (a *ActiveExcelHook) ExcelExportLevel() (string, error) {
	if a.Level == 3 {
		return "高", nil
	}

	return "", nil
}

type IdleExcelHook struct {
	Tag string `excel:"标签"`
}

func (i *IdleExcelHook) ExcelTag(raw string) error {
	i.Tag = raw

	return nil
}

func (i *IdleExcelHook) ExcelExportTag() (string, error) {
	return i.Tag, nil
}

type multiEmbedHookRow struct {
	*ActiveExcelHook
	*IdleExcelHook
	Name string `excel:"姓名"`
}

func TestNilOptionalEmbedDoesNotBlockOtherHooks(t *testing.T) {
	sc, err := schema.New(ownHookRow{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := bind.MatchColumns(sc, map[int]string{0: "备注", 1: "等级", 2: "姓名"})
	if err != nil {
		t.Fatal(err)
	}
	row, err := bind.BindRow[ownHookRow](m, []string{"N", "A", "甲"})
	if err != nil {
		t.Fatal(err)
	}
	if row.Grade != 1 || row.Name != "甲" || row.OptionalExportHook == nil || row.Note != "N" {
		t.Fatalf("import row=%+v optional=%+v", row, row.OptionalExportHook)
	}

	value := ownHookRow{Grade: 2, Name: "乙"}
	cells, err := bind.ExportRow(sc, value)
	if err != nil {
		t.Fatal(err)
	}
	if len(cells) != 3 || cells[0] != "" || cells[1] != "B" || cells[2] != "乙" {
		t.Fatalf("export cells=%v", cells)
	}
	if value.OptionalExportHook != nil {
		t.Fatalf("export allocated nil optional embed: %+v", value.OptionalExportHook)
	}

	shadowSchema, err := schema.New(directShadowHookRow{})
	if err != nil {
		t.Fatal(err)
	}
	shadowCells, err := bind.ExportRow(shadowSchema, directShadowHookRow{Grade: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(shadowCells) != 1 || shadowCells[0] != "DIRECT" {
		t.Fatalf("shadowed direct hook cells=%v", shadowCells)
	}

	multiSchema, err := schema.New(multiEmbedHookRow{})
	if err != nil {
		t.Fatal(err)
	}
	multi := multiEmbedHookRow{
		ActiveExcelHook: &ActiveExcelHook{Level: 3},
		Name:            "甲",
	}
	multiCells, err := bind.ExportRow(multiSchema, multi)
	if err != nil {
		t.Fatal(err)
	}
	if len(multiCells) != 3 || multiCells[0] != "高" || multiCells[1] != "" || multiCells[2] != "甲" {
		t.Fatalf("multi-embed cells=%v", multiCells)
	}
	if multi.IdleExcelHook != nil {
		t.Fatalf("export allocated nil idle embed: %+v", multi.IdleExcelHook)
	}
	multiCells, err = bind.ExportRow(multiSchema, multiEmbedHookRow{Name: "丙"})
	if err != nil {
		t.Fatalf("all-nil embed export: %v", err)
	}
	if len(multiCells) != 3 || multiCells[0] != "" || multiCells[1] != "" || multiCells[2] != "丙" {
		t.Fatalf("all-nil embed cells=%v", multiCells)
	}
}

type hiddenHookBase struct {
	Score int `excel:"分数"`
}

func (h *hiddenHookBase) ExcelScore(string) error {
	h.Score = 42

	return nil
}

func (h *hiddenHookBase) ExcelExportScore() (string, error) {
	return "HIDDEN", nil
}

func (h *hiddenHookBase) ExcelField(string, string) (bool, error) {
	return false, nil
}

func (h *hiddenHookBase) ExcelExportField(string) (string, bool, error) {
	return "", false, nil
}

type hiddenEmbedRow struct {
	*hiddenHookBase
	Grade int    `excel:"等级"`
	Name  string `excel:"姓名"`
	Code  string `excel:"编码"`
}

func (r *hiddenEmbedRow) ExcelGrade(raw string) error {
	switch raw {
	case "A":
		r.Grade = 1
	case "B":
		r.Grade = 2
	default:
		return fmt.Errorf("unknown grade %q", raw)
	}

	return nil
}

func (r *hiddenEmbedRow) ExcelExportGrade() (string, error) {
	switch r.Grade {
	case 1:
		return "A", nil
	case 2:
		return "B", nil
	default:
		return "", nil
	}
}

func (r *hiddenEmbedRow) ExcelField(header, raw string) (bool, error) {
	if header != "编码" {
		return false, nil
	}
	r.Code = "X-" + raw

	return true, nil
}

func (r *hiddenEmbedRow) ExcelExportField(header string) (string, bool, error) {
	if header != "编码" {
		return "", false, nil
	}

	return "X-" + r.Code, true, nil
}

func TestOuterHooksSurviveUnexportedNilEmbed(t *testing.T) {
	sc := schema.Schema{Columns: []schema.Column{
		{Header: "编码", FieldPath: "Code"},
		{Header: "等级", FieldPath: "Grade"},
		{Header: "姓名", FieldPath: "Name"},
	}}
	m, err := bind.MatchColumns(sc, map[int]string{0: "编码", 1: "等级", 2: "姓名"})
	if err != nil {
		t.Fatal(err)
	}
	row, err := bind.BindRow[hiddenEmbedRow](m, []string{"9", "A", "甲"})
	if err != nil {
		t.Fatal(err)
	}
	if row.hiddenHookBase != nil {
		t.Fatalf("import allocated unexported embed: %+v", row.hiddenHookBase)
	}
	if row.Code != "X-9" || row.Grade != 1 || row.Name != "甲" {
		t.Fatalf("import row=%+v", row)
	}

	value := hiddenEmbedRow{Grade: 2, Name: "乙", Code: "7"}
	cells, err := bind.ExportRow(sc, value)
	if err != nil {
		t.Fatal(err)
	}
	if len(cells) != 3 || cells[0] != "X-7" || cells[1] != "B" || cells[2] != "乙" {
		t.Fatalf("export cells=%v", cells)
	}

	scoreSchema := schema.Schema{Columns: []schema.Column{
		{Header: "分数", FieldPath: "hiddenHookBase.Score"},
	}}
	scoreMapping, err := bind.MatchColumns(scoreSchema, map[int]string{0: "分数"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bind.BindRow[hiddenEmbedRow](scoreMapping, []string{"10"}); err == nil ||
		!strings.Contains(err.Error(), "cannot allocate nil pointer") {
		t.Fatalf("nil promoted import err=%v", err)
	}
	scoreCells, err := bind.ExportRow(scoreSchema, hiddenEmbedRow{})
	if err != nil {
		t.Fatalf("nil promoted export: %v", err)
	}
	if len(scoreCells) != 1 || scoreCells[0] != "" {
		t.Fatalf("nil promoted cells=%v", scoreCells)
	}
}
