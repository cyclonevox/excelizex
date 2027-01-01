package excelizex

import (
	"fmt"

	"github.com/cyclonevox/excelizex/layout"
	"github.com/cyclonevox/excelizex/schema"
)

// Sheet is a fluent handle for one worksheet.
type Sheet struct {
	wb     *Workbook
	name   string
	layout layout.Layout
	schema *schema.Schema
	notice string
}

// Sheet selects a worksheet by name.
func (wb *Workbook) Sheet(name string) *Sheet {
	return &Sheet{
		wb:     wb,
		name:   name,
		layout: layout.NoticeHeaderData{},
	}
}

// WithLayout sets the physical layout for this sheet.
func (s *Sheet) WithLayout(l layout.Layout) *Sheet {
	if l != nil {
		s.layout = l
	}

	return s
}

// WithSchema overrides schema parsed from the row type. The sheet stores a
// deep copy of sc.Columns (and each column's Style slice), so later mutations
// by the caller cannot change the sheet's schema or leave cached validation
// results stale.
func (s *Sheet) WithSchema(sc schema.Schema) *Sheet {
	cp := sc.Clone()
	s.schema = &cp

	return s
}

func (s *Sheet) schemaValidationError() error {
	if s == nil {
		return fmt.Errorf("sheet: nil sheet")
	}
	if s.schema == nil {
		return nil
	}

	return s.schema.Validate()
}

// WithNotice sets the expected notice text for validation (optional).
func (s *Sheet) WithNotice(text string) *Sheet {
	s.notice = text

	return s
}

// Read begins a generic read pipeline for row type T.
// Use as: excelizex.Read[StudentRow](wb.Sheet("导入").WithLayout(...))
//
// Read is a package-level generic function; Sheet has no Read method because
// Go does not allow generic methods on types.
func Read[T any](s *Sheet) *ReadBuilder[T] {
	return &ReadBuilder[T]{
		sheet:       s,
		validators:  nil,
		concurrency: 1,
	}
}

// Write begins a generic write pipeline for row type T.
// Use as: excelizex.Write[StudentRow](wb.Sheet("导入").WithLayout(...)).Rows(...).Apply()
//
// Write is a package-level generic function; Sheet has no Write method because
// Go does not allow generic methods on types.
func Write[T any](s *Sheet) *WriteBuilder[T] {
	return &WriteBuilder[T]{
		sheet: s,
	}
}
