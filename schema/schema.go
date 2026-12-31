package schema

import (
	"fmt"
	"reflect"
)

// Column describes one logical Excel column derived from struct tags.
type Column struct {
	Header string
	// FieldPath is the full Go field path, including named and anonymous inline
	// embedding segments (for example "Addr.City" or "Left.Code").
	FieldPath  string
	Validate   string
	Style      []string
	TimeLayout string
}

// Schema is the logical column model; it does not know physical header rows.
type Schema struct {
	Columns []Column
	// Notice is the full field path of the field tagged excel:"notice", including
	// inline embedding segments (for example "Notice" or "Meta.Note").
	Notice string
	// ExtendField is the FieldPath of a map[string]string tagged excel:",extend"
	// (or excel:"extend"). Extra sheet columns bind into that map; it is not itself a column.
	ExtendField string
}

// New builds a Schema from a struct value or pointer.
func New(v any) (Schema, error) {
	t, err := typeOf(v)
	if err != nil {
		return Schema{}, err
	}

	return FromType(t)
}

// FromType builds a Schema from a struct type.
func FromType(t reflect.Type) (Schema, error) {
	if t == nil {
		return Schema{}, fmt.Errorf("schema: nil type")
	}
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return Schema{}, fmt.Errorf("schema: expected struct, got %s", t.Kind())
	}
	var s Schema
	if err := walkStruct(t, "", &s, make(map[reflect.Type]bool)); err != nil {
		return Schema{}, err
	}
	if err := s.Validate(); err != nil {
		return Schema{}, err
	}

	return s, nil
}

// Validate reports schema legality errors such as empty or duplicate headers.
func (s Schema) Validate() error {
	seen := make(map[string]string, len(s.Columns))
	for _, c := range s.Columns {
		if c.Header == "" {
			return fmt.Errorf("schema: empty column header for field %q", c.FieldPath)
		}
		if prev, ok := seen[c.Header]; ok {
			return fmt.Errorf("schema: duplicate header %q (%s and %s)", c.Header, prev, c.FieldPath)
		}
		seen[c.Header] = c.FieldPath
	}

	return nil
}

// ColumnByHeader returns the column with the given header, if any.
func (s Schema) ColumnByHeader(header string) (Column, bool) {
	for _, c := range s.Columns {
		if c.Header == header {
			return c, true
		}
	}

	return Column{}, false
}
