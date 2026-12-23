package convert_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/cyclonevox/excelizex/convert"
)

type ptrText int

func (p *ptrText) MarshalText() ([]byte, error) {
	if *p == 0 {
		return nil, errors.New("zero")
	}
	return []byte("P" + string(rune('0'+*p))), nil
}

func TestFromPointerReceiverMarshalText(t *testing.T) {
	// Non-addressable value.
	s, err := convert.From(reflect.ValueOf(ptrText(3)), "")
	if err != nil || s != "P3" {
		t.Fatalf("value: %q err=%v", s, err)
	}
	// Addressable value.
	v := ptrText(4)
	s, err = convert.From(reflect.ValueOf(&v).Elem(), "")
	if err != nil || s != "P4" {
		t.Fatalf("addressable: %q err=%v", s, err)
	}
	// Error propagation.
	if _, err := convert.From(reflect.ValueOf(ptrText(0)), ""); err == nil {
		t.Fatal("expected marshal error")
	}
}
