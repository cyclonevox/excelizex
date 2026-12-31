package bind

import (
	"fmt"
	"reflect"

	"github.com/cyclonevox/excelizex/convert"
	"github.com/cyclonevox/excelizex/schema"
)

// ExportRow formats one struct instance into cell strings aligned to schema column order.
// Export is read-only: nil inline pointers along a path produce empty cells without
// allocating or mutating the row. extraHeaders, if given, are appended from the extend
// map (excel:",extend"); named string-keyed string map types are supported.
func ExportRow[T any](sc schema.Schema, row T, extraHeaders ...string) ([]string, error) {
	if err := sc.Validate(); err != nil {
		return nil, err
	}
	v := reflect.ValueOf(row)
	for v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return nil, fmt.Errorf("bind: nil row")
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return nil, fmt.Errorf("bind: expected struct row, got %s", v.Kind())
	}
	out := make([]string, len(sc.Columns)+len(extraHeaders))
	plan := exportPlanFor(structTypeOf(v))
	var catchAll ExcelFieldExporter
	if plan.hasCatchAll && hookPathReady(v, plan.catchAllPath) {
		if ptr := rowPointer(v); ptr.IsValid() {
			if ca, ok := ptr.Interface().(ExcelFieldExporter); ok {
				catchAll = ca
			}
		}
	}
	for i, col := range sc.Columns {
		if s, handled, err := tryExcelExport(v, col.FieldPath, col.Header, catchAll); handled {
			if err != nil {
				return nil, fmt.Errorf("%s: %w", col.Header, err)
			}
			out[i] = s

			continue
		}
		field, found, err := fieldByPathReadOnly(v, col.FieldPath)
		if err != nil {
			return nil, err
		}
		if !found {
			continue
		}
		s, err := convert.From(field, col.TimeLayout)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", col.Header, err)
		}
		out[i] = s
	}
	if len(extraHeaders) == 0 {
		return out, nil
	}
	ext, err := extendMapValue(sc, v)
	if err != nil {
		return nil, err
	}
	for i, h := range extraHeaders {
		out[len(sc.Columns)+i] = ext[h]
	}

	return out, nil
}

// ExtendMap returns the row's excel:",extend" map as map[string]string, or nil if the
// schema has none or a pointer along the path is nil.
func ExtendMap[T any](sc schema.Schema, row T) (map[string]string, error) {
	if sc.ExtendField == "" {
		return nil, nil
	}
	v := reflect.ValueOf(row)
	for v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return nil, nil
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return nil, fmt.Errorf("bind: expected struct row, got %s", v.Kind())
	}

	return extendMapValue(sc, v)
}

func extendMapValue(sc schema.Schema, v reflect.Value) (map[string]string, error) {
	if sc.ExtendField == "" {
		return nil, nil
	}
	field, found, err := fieldByPathReadOnly(v, sc.ExtendField)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	for field.Kind() == reflect.Ptr {
		if field.IsNil() {
			return nil, nil
		}
		field = field.Elem()
	}
	if field.Kind() != reflect.Map || field.IsNil() {
		return nil, nil
	}
	if field.Type().Key().Kind() != reflect.String || field.Type().Elem().Kind() != reflect.String {
		return nil, fmt.Errorf("bind: extend field %s is not map[string]string", sc.ExtendField)
	}
	out := make(map[string]string, field.Len())
	iter := field.MapRange()
	for iter.Next() {
		out[iter.Key().String()] = iter.Value().String()
	}

	return out, nil
}
