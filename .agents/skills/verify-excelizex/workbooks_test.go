// Inspect persisted workbooks independently of the example processes.
package verify_test

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cyclonevox/excelizex"
	"github.com/cyclonevox/excelizex/layout"
	"github.com/xuri/excelize/v2"
)

func runDir(t *testing.T) string {
	t.Helper()
	root := os.Getenv("EXCELIZEX_RUN")
	if root == "" {
		t.Fatal("run the verify script to generate example files first")
	}
	return root
}

func reopen(t *testing.T, example, file, sheet string, count int) (*excelize.File, [][]string) {
	t.Helper()
	f, err := excelize.OpenFile(filepath.Join(runDir(t), example, file))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	})
	rows, err := f.GetRows(sheet)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != count {
		t.Fatalf("%s: got %d rows including headers, want %d", file, len(rows), count)
	}
	t.Logf("reopened %s / %s, rows=%d", file, sheet, count)
	return f, rows
}

func TestEnrollmentFiles(t *testing.T) {
	const sheet = "考生导入"
	_, template := reopen(t, "enrollment", "1-考生模板.xlsx", sheet, 2)
	if !slices.Equal(template[1], []string{"姓名", "身份证", "年龄", "年级"}) {
		t.Fatal("wrong template headers", template[1])
	}
	_, filled := reopen(t, "enrollment", "2-班主任交回.xlsx", sheet, 8)
	_, returned := reopen(t, "enrollment", "3-退回-带错误列.xlsx", sheet, 5)
	if !slices.Equal(returned[0], template[0]) || !slices.Equal(returned[1], append(slices.Clone(template[1]), "错误原因")) {
		t.Fatal("notice or error header mismatch")
	}
	for i, sourceRow := range []int{5, 6, 8} {
		row := returned[i+2]
		if len(row) != 5 || !slices.Equal(row[:4], filled[sourceRow-1]) || strings.TrimSpace(row[4]) == "" {
			t.Fatalf("returned row %d must preserve source row %d and explain the error", i+3, sourceRow)
		}
	}
	_, fixed := reopen(t, "enrollment", "4-班主任改完.xlsx", sheet, 5)
	_, roster := reopen(t, "enrollment", "5-已录取名单.xlsx", sheet, 8)
	var names []string
	for _, row := range roster[2:] {
		if len(row) != 4 || len(row[1]) != 18 || (row[3] != "A" && row[3] != "B") {
			t.Fatal("invalid final roster row")
		}
		names = append(names, row[0])
	}
	slices.Sort(names)
	want := []string{"张三", "李四", "王五", "赵六", "钱七", "周九"}
	slices.Sort(want)
	if !slices.Equal(names, want) {
		t.Fatalf("roster names %q, want %q", names, want)
	}
	for _, row := range fixed[2:] {
		if len(row) < 4 || !slices.ContainsFunc(roster[2:], func(r []string) bool { return slices.Equal(r, row[:4]) }) {
			t.Fatal("corrected row missing from final roster")
		}
	}
	t.Logf("returned source rows [5 6 8], final roster %v", names)
}

func TestScoreFiles(t *testing.T) {
	const sheet = "期末成绩"
	_, template := reopen(t, "scores", "1-成绩模板.xlsx", sheet, 3)
	_, filled := reopen(t, "scores", "2-已填成绩.xlsx", sheet, 5)
	f, summary := reopen(t, "scores", "3-汇总导出.xlsx", sheet, 5)
	if !slices.Equal(summary[2], []string{"姓名", "年级", "班级", "语文", "数学", "英语"}) ||
		!slices.Equal(summary[3], []string{"张三", "高一", "1班", "90", "88", "85"}) ||
		!slices.Equal(summary[4], []string{"李四", "高二", "3班", "76", "92", "80"}) {
		t.Fatalf("unexpected headers or scores %q", summary[2:])
	}
	for i, row := range summary {
		if !slices.Equal(row, filled[i]) || (i < len(template) && !slices.Equal(row, template[i])) {
			t.Fatalf("template, filled sheet or streamed summary differ on row %d", i+1)
		}
	}
	merges, err := f.GetMergeCells(sheet)
	if err != nil {
		t.Fatal(err)
	}
	var spans []string
	for _, m := range merges {
		spans = append(spans, m.GetStartAxis()+":"+m.GetEndAxis())
	}
	slices.Sort(spans)
	if !slices.Equal(spans, []string{"A2:C2", "D2:F2"}) {
		t.Fatalf("unexpected merged regions %v", spans)
	}
	validations, err := f.GetDataValidations(sheet)
	if err != nil {
		t.Fatal(err)
	}
	formulas := map[string]string{}
	for _, dv := range validations {
		formulas[dv.Sqref] = dv.Formula1
	}
	if len(validations) != 2 || formulas["B4:B1048576"] == "" || !strings.Contains(formulas["C4:C1048576"], "INDIRECT") {
		t.Fatalf("expected grade and class dropdowns, got %v", formulas)
	}
	t.Logf("scores=%q merges=%v validations=%v", summary[3:], spans, formulas)
}

// Removing one sheet's lists must preserve another sheet's local names and a
// user's sheet that happens to share the helper suffix.
func TestMultiSheetReopen(t *testing.T) {
	type region struct {
		Province string `excel:"省"`
		City     string `excel:"市"`
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	w := excelizex.New()
	defer func() { check(w.Close()) }()
	write := func(sheet string) *excelizex.WriteBuilder[region] {
		return excelizex.Write[region](w.Sheet(sheet).WithLayout(layout.HeaderData{}))
	}
	cascade := func(sheet string) *excelizex.WriteBuilder[region] {
		return write(sheet).Cascade("市", "省", map[string][]string{"浙江": {"杭州"}})
	}
	row := region{"浙江", "杭州"}
	check(cascade("甲").Rows(row).Apply())
	check(cascade("乙").Stream(func(yield func(region) error) error { return yield(row) }).Apply())
	_, err := w.File().NewSheet("备份_tree")
	check(err)
	check(w.File().SetCellStr("备份_tree", "A1", "用户内容"))
	check(w.File().SetDefinedName(&excelize.DefinedName{Name: "UserRange", Scope: "乙", RefersTo: "'备份_tree'!$A$1"}))

	snapshot := func(file string) {
		t.Helper()
		var buf bytes.Buffer
		check(w.Save(&buf))
		check(os.WriteFile(filepath.Join(runDir(t), file), buf.Bytes(), 0600))
		check(w.Close())
		next, err := excelizex.Open(&buf)
		check(err)
		w = next
		f := w.File()
		for _, c := range []struct{ sheet, cell, want string }{
			{"备份_tree", "A1", "用户内容"}, {"乙", "B2", "杭州"}, {"乙_tree", "A1", "杭州"}, {"乙_opts", "A1", "浙江"},
		} {
			got, err := f.GetCellValue(c.sheet, c.cell)
			check(err)
			if got != c.want {
				t.Fatalf("%s %s!%s = %q, want %q", file, c.sheet, c.cell, got, c.want)
			}
		}
		refs := map[string]string{}
		for _, n := range f.GetDefinedName() {
			if n.Scope == "乙" {
				refs[n.Name] = n.RefersTo
			}
		}
		if refs["UserRange"] != "'备份_tree'!$A$1" || refs["excelizex_c1_浙江"] != "'乙_tree'!$A$1:$A$1" {
			t.Fatalf("%s references: %v", file, refs)
		}
		dvs, err := f.GetDataValidations("乙")
		check(err)
		if len(dvs) != 2 || !slices.ContainsFunc(dvs, func(dv *excelize.DataValidation) bool {
			return dv.Sqref == "B2:B1048576" && dv.Formula1 == `INDIRECT("excelizex_c1_"&$A2)`
		}) {
			t.Fatalf("%s missing dependent validation on 乙", file)
		}
		t.Logf("%s preserved 乙 and 备份_tree, local names %v", file, refs)
	}
	snapshot("before.xlsx")
	check(write("甲").Template().Apply())
	snapshot("cleared.xlsx")
	for _, s := range []string{"甲_tree", "甲_opts"} {
		idx, err := w.File().GetSheetIndex(s)
		check(err)
		if idx >= 0 {
			t.Fatalf("orphan %s", s)
		}
	}
	check(cascade("甲").Template().Apply())
	if err := cascade("备份").Template().Apply(); err == nil {
		t.Fatal("unowned sheet conflict accepted")
	}
	snapshot("rebuilt.xlsx")
}
