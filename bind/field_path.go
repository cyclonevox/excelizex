package bind

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
)

// pathStep is one segment of a schema FieldPath on a concrete struct type.
// index is StructField.Index from FieldByName at that level (may be multi for embedding).
type pathStep struct {
	index []int
}

type fieldPathPlan struct {
	steps []pathStep
}

type fieldPathCacheKey struct {
	typ  reflect.Type
	path string
}

var fieldPathCache sync.Map // fieldPathCacheKey -> *fieldPathPlan

func fieldByPath(v reflect.Value, path string) (reflect.Value, error) {
	root := structTypeOf(v)
	if root == nil {
		return reflect.Value{}, fmt.Errorf("bind: invalid path %q", path)
	}
	plan, err := fieldPathPlanFor(root, path)
	if err != nil {
		return reflect.Value{}, err
	}

	return fieldByPlan(v, plan)
}

// fieldByPathReadOnly walks a schema path without allocating nil pointers.
// The boolean result is false when the path is absent because a pointer along
// the way is nil; callers exporting rows treat that as an empty cell.
func fieldByPathReadOnly(v reflect.Value, path string) (reflect.Value, bool, error) {
	root := structTypeOf(v)
	if root == nil {
		return reflect.Value{}, false, fmt.Errorf("bind: invalid path %q", path)
	}
	plan, err := fieldPathPlanFor(root, path)
	if err != nil {
		return reflect.Value{}, false, err
	}
	cur := v
	for _, st := range plan.steps {
		var ok bool
		cur, ok, err = fieldByIndexReadOnly(cur, st.index)
		if err != nil {
			return reflect.Value{}, false, err
		}
		if !ok {
			return reflect.Value{}, false, nil
		}
	}

	return cur, true, nil
}

// LookupFieldReadOnly resolves a full field path on row without allocating nil
// pointers. The bool is false when row or a pointer along the path is nil.
func LookupFieldReadOnly(row any, path string) (reflect.Value, bool, error) {
	if row == nil {
		return reflect.Value{}, false, nil
	}
	v := reflect.ValueOf(row)
	for v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return reflect.Value{}, false, nil
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return reflect.Value{}, false, fmt.Errorf("bind: expected struct row, got %s", v.Kind())
	}

	return fieldByPathReadOnly(v, path)
}

func fieldPathPlanFor(root reflect.Type, path string) (*fieldPathPlan, error) {
	key := fieldPathCacheKey{typ: root, path: path}
	if v, ok := fieldPathCache.Load(key); ok {
		return v.(*fieldPathPlan), nil
	}
	plan, err := buildFieldPathPlan(root, path)
	if err != nil {
		return nil, err
	}
	actual, _ := fieldPathCache.LoadOrStore(key, plan)

	return actual.(*fieldPathPlan), nil
}

func buildFieldPathPlan(root reflect.Type, path string) (*fieldPathPlan, error) {
	parts := strings.Split(path, ".")
	t := root
	steps := make([]pathStep, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			continue
		}
		for t.Kind() == reflect.Ptr {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct {
			return nil, fmt.Errorf("bind: invalid path %q", path)
		}
		f, ok := t.FieldByName(p)
		if !ok {
			return nil, fmt.Errorf("bind: unknown field %q in path %q", p, path)
		}
		idx := append([]int(nil), f.Index...)
		steps = append(steps, pathStep{index: idx})
		t = f.Type
	}
	if len(steps) == 0 {
		return nil, fmt.Errorf("bind: invalid path %q", path)
	}

	return &fieldPathPlan{steps: steps}, nil
}

func fieldByPlan(v reflect.Value, plan *fieldPathPlan) (reflect.Value, error) {
	cur := v
	for _, st := range plan.steps {
		var err error
		cur, err = fieldByIndexAlloc(cur, st.index)
		if err != nil {
			return reflect.Value{}, err
		}
	}

	return cur, nil
}

func fieldByIndexAlloc(cur reflect.Value, index []int) (reflect.Value, error) {
	for _, idx := range index {
		for cur.Kind() == reflect.Ptr {
			if cur.IsNil() {
				if !cur.CanSet() {
					return reflect.Value{}, fmt.Errorf("bind: cannot allocate nil pointer in path")
				}
				cur.Set(reflect.New(cur.Type().Elem()))
			}
			cur = cur.Elem()
		}
		if cur.Kind() != reflect.Struct {
			return reflect.Value{}, fmt.Errorf("bind: invalid field path walk")
		}
		cur = cur.Field(idx)
		if !cur.IsValid() {
			return reflect.Value{}, fmt.Errorf("bind: invalid field index %v", index)
		}
	}

	return cur, nil
}

func fieldByIndexReadOnly(cur reflect.Value, index []int) (reflect.Value, bool, error) {
	for _, idx := range index {
		for cur.Kind() == reflect.Ptr {
			if cur.IsNil() {
				return reflect.Value{}, false, nil
			}
			cur = cur.Elem()
		}
		if cur.Kind() != reflect.Struct {
			return reflect.Value{}, false, fmt.Errorf("bind: invalid field path walk")
		}
		cur = cur.Field(idx)
		if !cur.IsValid() {
			return reflect.Value{}, false, fmt.Errorf("bind: invalid field index %v", index)
		}
	}

	return cur, true, nil
}
