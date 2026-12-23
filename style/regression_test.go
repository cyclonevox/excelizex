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
