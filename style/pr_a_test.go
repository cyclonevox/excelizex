package style_test

import (
	"testing"

	"github.com/cyclonevox/excelizex/style"
	"github.com/xuri/excelize/v2"
)

func TestRegisterRejectsTypedNilStyle(t *testing.T) {
	f := excelize.NewFile()
	t.Cleanup(func() { _ = f.Close() })
	reg := style.NewRegistry(f)

	var typedNil *style.DefaultStyle
	if err := reg.Register(typedNil); err == nil {
		t.Fatal("expected typed-nil style error")
	}
	if err := reg.Register(nil); err == nil {
		t.Fatal("expected nil style error")
	}
}

func TestAppendTypedNilAndNilBaseSemantics(t *testing.T) {
	base := style.New("base", &excelize.Style{
		NumFmt: 49,
		Font:   &excelize.Font{Bold: true},
	})
	var typedNil *style.DefaultStyle

	for _, other := range []style.Style{nil, typedNil} {
		merged := base.Append(other)
		if merged.Name() != "base" {
			t.Fatalf("name=%q", merged.Name())
		}
		es := merged.ExcelStyle()
		if es == nil || es.NumFmt != 49 || es.Font == nil || !es.Font.Bold {
			t.Fatalf("merged=%+v", es)
		}
		if es == base.ExcelStyle() {
			t.Fatal("Append(nil) must not return the original style pointer")
		}
		es.NumFmt = 99
		if base.ExcelStyle().NumFmt != 49 {
			t.Fatalf("mutating merged style changed base: %+v", base.ExcelStyle())
		}
	}

	empty := style.New("empty", nil)
	if empty.Name() != "empty" || empty.ExcelStyle() != nil {
		t.Fatalf("empty style name=%q raw=%+v", empty.Name(), empty.ExcelStyle())
	}
	fromEmpty := empty.Append(base)
	if fromEmpty.Name() != "empty+base" {
		t.Fatalf("name=%q", fromEmpty.Name())
	}
	esFromEmpty := fromEmpty.ExcelStyle()
	if esFromEmpty == nil || esFromEmpty.NumFmt != 49 || esFromEmpty.Font == nil || !esFromEmpty.Font.Bold {
		t.Fatalf("from empty=%+v", esFromEmpty)
	}
	if esFromEmpty == base.ExcelStyle() {
		t.Fatal("empty.Append(base) must clone base formatting")
	}
	esFromEmpty.NumFmt = 7
	if base.ExcelStyle().NumFmt != 49 {
		t.Fatalf("mutating clone changed base: %+v", base.ExcelStyle())
	}

	intoEmpty := base.Append(empty)
	if intoEmpty.Name() != "base+empty" {
		t.Fatalf("name=%q", intoEmpty.Name())
	}
	esIntoEmpty := intoEmpty.ExcelStyle()
	if esIntoEmpty == nil || esIntoEmpty.NumFmt != 49 || esIntoEmpty.Font == nil || !esIntoEmpty.Font.Bold {
		t.Fatalf("into empty=%+v", esIntoEmpty)
	}
	if esIntoEmpty == base.ExcelStyle() {
		t.Fatal("base.Append(empty) must clone base formatting")
	}
	esIntoEmpty.NumFmt = 11
	if base.ExcelStyle().NumFmt != 49 {
		t.Fatalf("mutating nil-raw merge changed base: %+v", base.ExcelStyle())
	}
}
