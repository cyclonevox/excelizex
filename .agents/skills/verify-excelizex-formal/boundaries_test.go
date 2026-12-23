// Public API checks for the finite inputs of the three TLC models.
package formal_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"

	x "github.com/cyclonevox/excelizex"
	"github.com/cyclonevox/excelizex/layout"
	"github.com/xuri/excelize/v2"
)

type region struct {
	Province string `excel:"Province"`
	City     string `excel:"City"`
}
type record struct {
	Age int `excel:"Age"`
}

const target = "Sheet1"

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func sheet(w *x.Workbook, name string) *x.Sheet {
	return w.Sheet(name).WithLayout(layout.HeaderData{})
}

// Learn the markers from a real Apply, independently of the digest algorithm.
func markers(t *testing.T, name string) [2]string {
	w := x.New()
	defer w.Close()
	must(t, x.Write[region](sheet(w, name)).Template().Cascade("City", "Province", map[string][]string{"East": {"Alpha"}}).Apply())
	var out [2]string
	for i, s := range []string{"_opts", "_tree"} {
		p, e := w.File().GetSheetProps(name + s)
		must(t, e)
		if p.CodeName == nil || *p.CodeName == "" {
			t.Fatalf("missing marker for %s%s", name, s)
		}
		out[i] = *p.CodeName
	}
	return out
}

func TestCompanions(t *testing.T) {
	ours, other := markers(t, target), markers(t, "Other")
	owners := []string{"absent", "ours", "untagged", "foreign", "wrongKind"}
	for _, opts := range owners {
		for _, tree := range owners {
			for mask := 0; mask < 4; mask++ {
				t.Run(fmt.Sprintf("%s-%s-%d", opts, tree, mask), func(t *testing.T) {
					w := x.New()
					defer w.Close()
					f := w.File()
					must(t, f.SetCellStr(target, "A1", "original"))
					names := [2]string{target + "_opts", target + "_tree"}
					initial := [2]string{opts, tree}
					var tags [2]string
					conflict := false
					for i, name := range names {
						if initial[i] == "absent" {
							continue
						}
						_, e := f.NewSheet(name)
						must(t, e)
						must(t, f.SetCellStr(name, "A1", "original-"+name))
						tags[i] = map[string]string{"ours": ours[i], "foreign": other[i], "wrongKind": ours[1-i]}[initial[i]]
						if tag := tags[i]; tag != "" {
							must(t, f.SetSheetProps(name, &excelize.SheetPropsOptions{CodeName: &tag}))
						}
						if mask&(1<<i) != 0 && initial[i] != "ours" {
							conflict = true
						}
					}
					b := x.Write[region](sheet(w, target)).Template()
					if mask == 1 {
						b.Dropdown("Province", []string{"East"})
					}
					if mask >= 2 {
						b.Cascade("City", "Province", map[string][]string{"East": {"Alpha"}})
					}
					// A cycle currently reaches the tree-only plan. Only ownership is checked.
					if mask == 2 {
						b.Cascade("Province", "City", map[string][]string{"Alpha": {"East"}})
					}
					err := b.Apply()
					if (err != nil) != conflict || (conflict && !strings.Contains(err.Error(), "not owned")) {
						t.Fatalf("preflight: conflict=%v err=%v", conflict, err)
					}
					v, e := f.GetCellValue(target, "A1")
					must(t, e)
					if (conflict && v != "original") || (!conflict && v != "Province") {
						t.Fatalf("target A1=%q", v)
					}
					for i, name := range names {
						needed := mask&(1<<i) != 0
						preserve := conflict || (initial[i] != "ours" && initial[i] != "absent")
						exists := needed
						if preserve {
							exists = initial[i] != "absent"
						}
						idx, e := f.GetSheetIndex(name)
						must(t, e)
						if (idx >= 0) != exists {
							t.Fatalf("companion existence: %s index=%d want=%v", name, idx, exists)
						}
						if !exists {
							continue
						}
						v, e := f.GetCellValue(name, "A1")
						must(t, e)
						p, e := f.GetSheetProps(name)
						must(t, e)
						tag := ""
						if p.CodeName != nil {
							tag = *p.CodeName
						}
						if preserve && (v != "original-"+name || tag != tags[i]) {
							t.Fatalf("changed %s A1=%q tag=%q", name, v, tag)
						}
						if !preserve && (tag != ours[i] || v == "original-"+name) {
							t.Fatalf("did not refresh %s", name)
						}
					}
				})
			}
		}
	}
}

func prepare(t *testing.T, n, bad int) *x.Workbook {
	t.Helper()
	w := x.New()
	t.Cleanup(func() { must(t, w.Close()) })
	f := w.File()
	must(t, f.SetCellStr(target, "A1", "Age"))
	for i := 0; i < n; i++ {
		v := fmt.Sprint(i + 1)
		if bad&(1<<i) != 0 {
			v = "bad" + v
		}
		must(t, f.SetCellStr(target, fmt.Sprintf("A%d", i+2), v))
	}
	return w
}

func TestScan(t *testing.T) {
	for n := 0; n <= 3; n++ {
		for bad := 0; bad < 1<<n; bad++ {
			for _, fast := range []bool{false, true} {
				for _, mode := range []string{"collect", "each1", "each2", "map1", "map2"} {
					t.Run(fmt.Sprintf("%s-%d-%d-fast%v", mode, n, bad, fast), func(t *testing.T) {
						w := prepare(t, n, bad)
						r := x.Read[record](sheet(w, target))
						if fast {
							r.SetFailFast()
						}
						if strings.HasSuffix(mode, "2") {
							r.SetConcurrency(2)
						}
						ctx := context.Background()
						var res *x.Result
						var err error
						switch mode {
						case "collect":
							_, res, err = r.Collect(ctx)
						case "each1", "each2":
							res, err = r.Each(ctx, nil)
						default:
							res, err = x.EachMap(r, ctx, func(a record) (int, error) { return a.Age, nil }, func(x.Context, int) error { return nil })
						}
						partial := fast && bad != 0
						if res == nil || (err != nil) != partial || res.Complete() == partial || res.HasErrors() != (bad != 0) {
							t.Fatalf("scan status: partial=%v result=%v err=%v", partial, res, err)
						}
						checkRewrite(t, w, res, partial, bad)
					})
				}
			}
		}
	}
}

func checkRewrite(t *testing.T, w *x.Workbook, res *x.Result, partial bool, bad int) {
	t.Helper()
	before, e := w.File().GetRows(target)
	must(t, e)
	err := w.WriteErrors(res)
	after, e := w.File().GetRows(target)
	must(t, e)
	if partial && bad != 0 {
		if err == nil || !strings.Contains(err.Error(), "incomplete scan") {
			t.Fatalf("partial rewrite guard: %v", err)
		}
	} else {
		must(t, err)
	}
	if partial || bad == 0 {
		if !reflect.DeepEqual(before, after) {
			t.Fatalf("unexpected rewrite: %v -> %v", before, after)
		}
		return
	}
	if len(after) == 0 || !reflect.DeepEqual(after[0], []string{"Age", "错误原因"}) {
		t.Fatalf("repair header: %v", after)
	}
	next := 1
	for i := 0; i < len(before)-1; i++ {
		if bad&(1<<i) == 0 {
			continue
		}
		if len(after) <= next || len(after[next]) != 2 || after[next][0] != before[i+1][0] || after[next][1] == "" {
			t.Fatalf("missing failed row %d: %v", i+2, after)
		}
		next++
	}
	if len(after) != next {
		t.Fatalf("unexpected rows: %v", after)
	}
}

func TestFinalCancellation(t *testing.T) {
	for _, n := range []int{0, 1, 2} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			bad := 0
			if n == 2 {
				bad = 1
			}
			w := prepare(t, n, bad)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if n == 0 {
				cancel()
			}
			res, err := x.Read[record](sheet(w, target)).Each(ctx, func(x.Context, record) error { cancel(); return nil }, x.Concurrency(1))
			if !errors.Is(err, context.Canceled) || res == nil || res.Complete() || res.HasErrors() != (bad != 0) {
				t.Fatalf("final cancellation: result=%v err=%v", res, err)
			}
			checkRewrite(t, w, res, true, bad)
		})
	}
}

// The mutex reduces file operations to one serial order. Exercise every
// permutation, counting the two indistinguishable Close calls only once.
func TestLifetime(t *testing.T) {
	var visit func([]string)
	count := 0
	visit = func(seq []string) {
		if len(seq) < 6 {
			for _, op := range []string{"read", "save", "apply", "repair", "close"} {
				seen := 0
				for _, s := range seq {
					if s == op {
						seen++
					}
				}
				if seen == 0 || (op == "close" && seen == 1) {
					visit(append(seq, op))
				}
			}
			return
		}
		count++
		t.Run(strings.Join(seq, "-"), func(t *testing.T) {
			w := prepare(t, 1, 1)
			r := x.Read[record](sheet(w, target))
			ctx := context.Background()
			_, res, e := r.Collect(ctx)
			must(t, e)
			if !res.Complete() || !res.HasErrors() {
				t.Fatal("repair fixture is invalid")
			}
			closed := false
			for _, op := range seq {
				var err error
				switch op {
				case "read":
					_, _, err = r.Collect(ctx)
				case "save":
					err = w.Save(io.Discard)
				case "apply":
					err = x.Write[record](sheet(w, "Output")).Template().Apply()
				case "repair":
					err = w.WriteErrors(res)
				case "close":
					must(t, w.Close())
					closed = true
					if w.File() != nil {
						t.Fatal("handle retained after close")
					}
					continue
				}
				if closed {
					if err == nil || !strings.Contains(err.Error(), "workbook: closed") {
						t.Fatalf("%s after close: %v", op, err)
					}
				} else {
					must(t, err)
				}
			}
		})
	}
	visit(nil)
	if count != 360 {
		t.Fatalf("checked %d orders", count)
	}
}
