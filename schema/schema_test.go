package schema_test

import (
	"strings"
	"testing"

	"github.com/cyclonevox/excelizex/schema"
)

type inlineRow struct {
	Name string `excel:"姓名"`
	Addr struct {
		City   string `excel:"城市"`
		Street string `excel:"街道"`
	} `excel:",inline"`
	Skipped string `excel:"-"`
	Grade   int    `excel:"等级"`
}

type noticeRow struct {
	Notice string `excel:"notice"`
	Name   string `excel:"姓名" validate:"required"`
}

func TestParseBasicAndInline(t *testing.T) {
	sc, err := schema.New(inlineRow{})
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Columns) != 4 {
		t.Fatalf("columns: got %d want 4", len(sc.Columns))
	}
	want := map[string]string{
		"姓名": "Name",
		"城市": "Addr.City",
		"街道": "Addr.Street",
		"等级": "Grade",
	}
	for _, c := range sc.Columns {
		if c.FieldPath != want[c.Header] {
			t.Fatalf("header %q field path %q want %q", c.Header, c.FieldPath, want[c.Header])
		}
	}
}

func TestParseIgnoreAndNotice(t *testing.T) {
	sc, err := schema.New(noticeRow{})
	if err != nil {
		t.Fatal(err)
	}
	if sc.Notice != "Notice" {
		t.Fatalf("notice field name: %q", sc.Notice)
	}
	col, ok := sc.ColumnByHeader("姓名")
	if !ok || col.Validate != "required" {
		t.Fatalf("validate tag metadata: %+v", col)
	}
}

func TestParseStyleAndTime(t *testing.T) {
	type row struct {
		When string `excel:"日期" time:"2006-01-02" style:"header-red,body-blue"`
	}
	sc, err := schema.New(row{})
	if err != nil {
		t.Fatal(err)
	}
	c := sc.Columns[0]
	if c.TimeLayout != "2006-01-02" {
		t.Fatalf("time layout: %q", c.TimeLayout)
	}
	if len(c.Style) != 2 || c.Style[0] != "header-red" {
		t.Fatalf("style: %v", c.Style)
	}
}

func TestParseAnonymousEmbed(t *testing.T) {
	type inner struct {
		City string `excel:"城市"`
	}
	type row struct {
		inner
		Name string `excel:"姓名"`
	}
	sc, err := schema.New(row{})
	if err != nil {
		t.Fatal(err)
	}
	if len(sc.Columns) != 2 {
		t.Fatalf("columns: %d", len(sc.Columns))
	}
}

func TestParseAnonymousPointerEmbed(t *testing.T) {
	t.Run("exported embedded pointer accepted", func(t *testing.T) {
		type Inner struct {
			City string `excel:"城市"`
		}
		type row struct {
			*Inner
			Name string `excel:"姓名"`
		}
		sc, err := schema.New(row{})
		if err != nil {
			t.Fatal(err)
		}
		if len(sc.Columns) != 2 {
			t.Fatalf("columns: %d", len(sc.Columns))
		}
	})
	t.Run("unexported embedded pointer rejected", func(t *testing.T) {
		type inner struct {
			City string `excel:"城市"`
		}
		type row struct {
			*inner
			Name string `excel:"姓名"`
		}
		_, err := schema.New(row{})
		if err == nil {
			t.Fatal("expected unexported anonymous pointer embed error")
		}
		if !strings.Contains(err.Error(), "unexported anonymous pointer") {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}

func TestParseDuplicateHeader(t *testing.T) {
	type row struct {
		A string `excel:"姓名"`
		B string `excel:"姓名"`
	}
	if _, err := schema.New(row{}); err == nil {
		t.Fatal("expected duplicate header error")
	}
}

func TestParseExtendMap(t *testing.T) {
	type row struct {
		Name  string            `excel:"姓名"`
		Extra map[string]string `excel:",extend"`
	}
	sc, err := schema.New(row{})
	if err != nil {
		t.Fatal(err)
	}
	if sc.ExtendField != "Extra" {
		t.Fatalf("extend field: %q", sc.ExtendField)
	}
	if len(sc.Columns) != 1 || sc.Columns[0].Header != "姓名" {
		t.Fatalf("columns: %+v", sc.Columns)
	}
}

func TestParseExtendLegacyTag(t *testing.T) {
	type row struct {
		Extra map[string]string `excel:"extend"`
	}
	sc, err := schema.New(row{})
	if err != nil {
		t.Fatal(err)
	}
	if sc.ExtendField != "Extra" {
		t.Fatalf("extend field: %q", sc.ExtendField)
	}
}

func TestParseExtendMustBeStringMap(t *testing.T) {
	type row struct {
		Extra map[string]int `excel:",extend"`
	}
	if _, err := schema.New(row{}); err == nil {
		t.Fatal("expected type error")
	}
}

func TestParseMultipleExtend(t *testing.T) {
	type row struct {
		A map[string]string `excel:",extend"`
		B map[string]string `excel:"extend"`
	}
	if _, err := schema.New(row{}); err == nil {
		t.Fatal("expected duplicate extend error")
	}
}

func TestParseNilAndNonStruct(t *testing.T) {
	if _, err := schema.New(nil); err == nil {
		t.Fatal("expected nil error")
	}
	if _, err := schema.FromType(nil); err == nil {
		t.Fatal("expected nil type error")
	}
	if _, err := schema.New("x"); err == nil {
		t.Fatal("expected non-struct error")
	}
}
