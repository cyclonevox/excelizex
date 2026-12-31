package schema_test

import (
	"strings"
	"testing"

	"github.com/cyclonevox/excelizex/schema"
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

func TestParseEmbeddedFieldPaths(t *testing.T) {
	tests := []struct {
		name string
		v    any
		want map[string]string
	}{
		{
			name: "same-level",
			v:    RegBoth{},
			want: map[string]string{"左": "RegLeft.Code", "右": "RegRight.Code"},
		},
		{
			name: "shadowing",
			v:    RegShadow{},
			want: map[string]string{"左": "RegLeft.Code", "右": "Code"},
		},
		{
			name: "nested",
			v:    RegNested{},
			want: map[string]string{"左": "RegBoth.RegLeft.Code", "右": "RegBoth.RegRight.Code", "外": "Extra"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sc, err := schema.New(tt.v)
			if err != nil {
				t.Fatal(err)
			}
			if len(sc.Columns) != len(tt.want) {
				t.Fatalf("columns=%+v", sc.Columns)
			}
			for _, c := range sc.Columns {
				if tt.want[c.Header] != c.FieldPath {
					t.Fatalf("header %q path %q want %q", c.Header, c.FieldPath, tt.want[c.Header])
				}
			}
		})
	}
}

func TestParseAnonymousPointerPath(t *testing.T) {
	type row struct {
		*RegLeft
		Name string `excel:"名"`
	}
	sc, err := schema.New(row{})
	if err != nil {
		t.Fatal(err)
	}
	col, ok := sc.ColumnByHeader("左")
	if !ok || col.FieldPath != "RegLeft.Code" {
		t.Fatalf("columns=%+v", sc.Columns)
	}
}

func TestParseNamedStringMapExtend(t *testing.T) {
	type Extra map[string]string
	type row struct {
		Extra Extra `excel:",extend"`
	}
	sc, err := schema.New(row{})
	if err != nil {
		t.Fatal(err)
	}
	if sc.ExtendField != "Extra" {
		t.Fatalf("extend=%q", sc.ExtendField)
	}
}

type RegNoticeAddr struct {
	Note string `excel:"notice"`
	City string `excel:"市"`
}

func TestParseNoticeFullPath(t *testing.T) {
	tests := []struct {
		name string
		v    any
		want string
	}{
		{
			name: "top-level",
			v: struct {
				Note string `excel:"notice"`
			}{},
			want: "Note",
		},
		{
			name: "anonymous embed",
			v: struct {
				*RegNoticeAddr
				Province string `excel:"省"`
			}{},
			want: "RegNoticeAddr.Note",
		},
		{
			name: "named inline",
			v: struct {
				N        *RegNoticeAddr `excel:",inline"`
				Province string         `excel:"省"`
			}{},
			want: "N.Note",
		},
		{
			name: "nested inline",
			v: struct {
				Meta struct {
					Inner struct {
						Note string `excel:"notice"`
					} `excel:",inline"`
				} `excel:",inline"`
			}{},
			want: "Meta.Inner.Note",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sc, err := schema.New(tt.v)
			if err != nil {
				t.Fatal(err)
			}
			if sc.Notice != tt.want {
				t.Fatalf("notice=%q want %q", sc.Notice, tt.want)
			}
		})
	}
}

type cycleNode struct {
	Name string     `excel:"名"`
	Next *cycleNode `excel:",inline"`
}

type cycleLeft struct {
	Right *cycleRight `excel:",inline"`
}

type cycleRight struct {
	Left *cycleLeft `excel:",inline"`
	Name string     `excel:"名"`
}

func TestParseRecursiveInlineCycle(t *testing.T) {
	tests := []struct {
		name string
		v    any
	}{
		{name: "self", v: cycleNode{}},
		{name: "mutual", v: cycleLeft{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := schema.New(tt.v)
			if err == nil {
				t.Fatal("expected recursive inline type cycle error")
			}
			if !strings.Contains(err.Error(), "recursive inline type cycle") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
