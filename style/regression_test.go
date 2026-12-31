package style_test

import (
	"testing"

	"github.com/cyclonevox/excelizex/style"
	"github.com/xuri/excelize/v2"
)

func TestResolveCacheKeyPreservesBoundariesAndOrder(t *testing.T) {
	f := excelize.NewFile()
	t.Cleanup(func() { _ = f.Close() })
	reg := style.NewRegistry(f)
	if err := reg.Register(style.New("a+b", &excelize.Style{NumFmt: 1})); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(style.New("a", &excelize.Style{NumFmt: 49})); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(style.New("b", &excelize.Style{Font: &excelize.Font{Bold: true}})); err != nil {
		t.Fatal(err)
	}
	check := func(t *testing.T, idAB, idParts int) {
		t.Helper()
		stAB, err := f.GetStyle(idAB)
		if err != nil {
			t.Fatal(err)
		}
		stParts, err := f.GetStyle(idParts)
		if err != nil {
			t.Fatal(err)
		}
		if stAB.NumFmt != 1 {
			t.Fatalf("a+b NumFmt=%d", stAB.NumFmt)
		}
		if stParts.NumFmt != 49 || stParts.Font == nil || !stParts.Font.Bold {
			t.Fatalf("a,b style=%+v", stParts)
		}
	}
	t.Run("a+b first", func(t *testing.T) {
		idAB, err := reg.Resolve("a+b")
		if err != nil {
			t.Fatal(err)
		}
		idParts, err := reg.Resolve("a", "b")
		if err != nil {
			t.Fatal(err)
		}
		if idAB == idParts {
			t.Fatalf("cache collision: %d", idAB)
		}
		check(t, idAB, idParts)
	})
	t.Run("parts first", func(t *testing.T) {
		f2 := excelize.NewFile()
		t.Cleanup(func() { _ = f2.Close() })
		r2 := style.NewRegistry(f2)
		_ = r2.Register(style.New("a+b", &excelize.Style{NumFmt: 1}))
		_ = r2.Register(style.New("a", &excelize.Style{NumFmt: 49}))
		_ = r2.Register(style.New("b", &excelize.Style{Font: &excelize.Font{Bold: true}}))
		idParts, err := r2.Resolve("a", "b")
		if err != nil {
			t.Fatal(err)
		}
		idAB, err := r2.Resolve("a+b")
		if err != nil {
			t.Fatal(err)
		}
		if idAB == idParts {
			t.Fatalf("cache collision: %d", idAB)
		}
		stAB, _ := f2.GetStyle(idAB)
		stParts, _ := f2.GetStyle(idParts)
		if stAB.NumFmt != 1 || stParts.NumFmt != 49 || stParts.Font == nil || !stParts.Font.Bold {
			t.Fatalf("styles: a+b=%+v parts=%+v", stAB, stParts)
		}
	})
}

func TestRegisterInvalidatesOnlyActualMembers(t *testing.T) {
	f := excelize.NewFile()
	t.Cleanup(func() { _ = f.Close() })
	reg := style.NewRegistry(f)
	_ = reg.Register(style.New("a+b", &excelize.Style{NumFmt: 1}))
	_ = reg.Register(style.New("a", &excelize.Style{NumFmt: 49}))
	_ = reg.Register(style.New("b", &excelize.Style{Font: &excelize.Font{Bold: true}}))
	idAB, _ := reg.Resolve("a+b")
	idParts, _ := reg.Resolve("a", "b")

	// Re-registering "a+b" must not invalidate the cache for ("a","b").
	if err := reg.Register(style.New("a+b", &excelize.Style{NumFmt: 2})); err != nil {
		t.Fatal(err)
	}
	newAB, err := reg.Resolve("a+b")
	if err != nil {
		t.Fatal(err)
	}
	if newAB == idAB {
		t.Fatalf("a+b cache not invalidated: %d", newAB)
	}
	sameParts, err := reg.Resolve("a", "b")
	if err != nil || sameParts != idParts {
		t.Fatalf("parts cache unexpectedly invalidated: %d want %d err=%v", sameParts, idParts, err)
	}
	// Re-registering member "a" invalidates ("a","b") but not ("a+b").
	if err := reg.Register(style.New("a", &excelize.Style{NumFmt: 50})); err != nil {
		t.Fatal(err)
	}
	newParts, err := reg.Resolve("a", "b")
	if err != nil {
		t.Fatal(err)
	}
	if newParts == idParts {
		t.Fatalf("parts cache not invalidated after member change")
	}
	sameAB, err := reg.Resolve("a+b")
	if err != nil || sameAB != newAB {
		t.Fatalf("a+b cache unexpectedly invalidated: %d want %d err=%v", sameAB, newAB, err)
	}
}

func TestAppendPartialFontAndAlignmentPreserveBaseBooleans(t *testing.T) {
	base := style.New("header", &excelize.Style{
		Font:       &excelize.Font{Bold: true},
		Alignment:  &excelize.Alignment{WrapText: true, Vertical: "center"},
		Protection: &excelize.Protection{Locked: true},
	})
	fontOnly := style.New("red", &excelize.Style{
		Font: &excelize.Font{Color: "#FF0000", Italic: true},
	})
	merged := base.Append(fontOnly).ExcelStyle()
	if merged.Font == nil || !merged.Font.Bold || !merged.Font.Italic || merged.Font.Color != "#FF0000" {
		t.Fatalf("partial font merge lost base fields: %+v", merged.Font)
	}
	if merged.Alignment == nil || !merged.Alignment.WrapText || merged.Alignment.Vertical != "center" {
		t.Fatalf("partial font merge lost alignment: %+v", merged.Alignment)
	}

	alignOnly := style.New("left", &excelize.Style{
		Alignment: &excelize.Alignment{Horizontal: "left"},
	})
	merged = base.Append(alignOnly).ExcelStyle()
	if merged.Alignment == nil || !merged.Alignment.WrapText || merged.Alignment.Horizontal != "left" {
		t.Fatalf("partial alignment merge lost WrapText: %+v", merged.Alignment)
	}
	if merged.Font == nil || !merged.Font.Bold {
		t.Fatalf("partial alignment merge lost font: %+v", merged.Font)
	}
	if merged.Protection == nil || !merged.Protection.Locked {
		t.Fatalf("partial alignment merge lost protection: %+v", merged.Protection)
	}
}

func TestAppendProtectionLockedFalseIsIntentional(t *testing.T) {
	base := style.New("header", &excelize.Style{
		Font:       &excelize.Font{Bold: true},
		Protection: &excelize.Protection{Locked: true, Hidden: true},
	})
	unlocked := style.New("unlocked", &excelize.Style{
		Protection: &excelize.Protection{Locked: false},
	})
	merged := base.Append(unlocked).ExcelStyle()
	if merged.Font == nil || !merged.Font.Bold {
		t.Fatalf("unlocked merge lost bold: %+v", merged.Font)
	}
	if merged.Protection == nil || merged.Protection.Locked {
		t.Fatalf("expected explicit Locked=false to override base: %+v", merged.Protection)
	}
}

func TestRegistryPartialStyleKeepsBoldAndWrapText(t *testing.T) {
	f := excelize.NewFile()
	t.Cleanup(func() { _ = f.Close() })
	reg := style.NewRegistry(f)
	if err := reg.Register(style.New("header", &excelize.Style{
		Font:      &excelize.Font{Bold: true},
		Alignment: &excelize.Alignment{WrapText: true},
	})); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(style.New("red", &excelize.Style{
		Font: &excelize.Font{Color: "#FF0000"},
	})); err != nil {
		t.Fatal(err)
	}
	id, err := reg.Resolve("header", "red")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.SetCellStyle("Sheet1", "A1", "A1", id); err != nil {
		t.Fatal(err)
	}
	styleID, err := f.GetCellStyle("Sheet1", "A1")
	if err != nil {
		t.Fatal(err)
	}
	st, err := f.GetStyle(styleID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Font == nil || !st.Font.Bold || (st.Font.Color != "#FF0000" && st.Font.Color != "FF0000") {
		t.Fatalf("combined font=%+v", st.Font)
	}
	if st.Alignment == nil || !st.Alignment.WrapText {
		t.Fatalf("combined alignment=%+v", st.Alignment)
	}
}
