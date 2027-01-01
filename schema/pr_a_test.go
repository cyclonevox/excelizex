package schema_test

import (
	"testing"

	"github.com/cyclonevox/excelizex/schema"
)

func TestSchemaCloneDeepCopiesColumnsAndStyle(t *testing.T) {
	orig := schema.Schema{
		Columns: []schema.Column{
			{Header: "姓名", FieldPath: "Name", Style: []string{"header-red", "body"}},
			{Header: "年龄", FieldPath: "Age"},
		},
		Notice:      "Notice",
		ExtendField: "Extra",
	}
	cp := orig.Clone()
	if cp.Notice != "Notice" || cp.ExtendField != "Extra" || len(cp.Columns) != 2 {
		t.Fatalf("clone=%+v", cp)
	}
	orig.Columns[0].Header = "orig"
	orig.Columns[0].Style[0] = "orig-style"
	orig.Columns[0].FieldPath = "Orig"
	if cp.Columns[0].Header != "姓名" || cp.Columns[0].Style[0] != "header-red" ||
		cp.Columns[0].FieldPath != "Name" {
		t.Fatalf("clone aliased orig: %+v", cp.Columns[0])
	}
	cp.Columns[1].Header = "clone"
	if orig.Columns[1].Header != "年龄" {
		t.Fatalf("orig aliased clone: %+v", orig.Columns[1])
	}
}
