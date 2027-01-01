package excelizex

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/cyclonevox/excelizex/bind"
	"github.com/cyclonevox/excelizex/layout"
	"github.com/cyclonevox/excelizex/schema"
	"golang.org/x/sync/errgroup"
)

// Validator validates a bound row before Collect/Each invokes the business callback.
// The library does not interpret validate struct tags; wire your project's validator here.
//
// The row is always passed as *Row (a pointer to the bound struct), including when T is
// already a pointer type. Validators using Struct() (e.g. playground/validator) can set
// fields on the bound value. Callers that relied on receiving **Row when T is *Row need
// to adjust to the unified *Row contract.
type Validator interface {
	Validate(row any) error
}

// ReadBuilder configures and executes a typed read pipeline.
type ReadBuilder[T any] struct {
	sheet       *Sheet
	validators  []Validator
	concurrency int
	failFast    bool
}

// Validate adds row validators.
func (r *ReadBuilder[T]) Validate(v ...Validator) *ReadBuilder[T] {
	if r == nil {
		return nil
	}
	for _, validator := range v {
		if !isNilInterface(validator) {
			r.validators = append(r.validators, validator)
		}
	}

	return r
}

// Collect reads all rows into a slice (sequential, safe for aggregation).
// Row-level bind/validation errors are recorded in Result; a non-nil error is
// returned for configuration/header errors, FailFast aborts, or context cancellation.
// Result.Complete reports whether every data row was scanned normally.
func (r *ReadBuilder[T]) Collect(ctx context.Context) ([]T, *Result, error) {
	if r == nil {
		return nil, nil, fmt.Errorf("read: nil read builder")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	sc, err := r.schemaForRead()
	if err != nil {
		return nil, nil, err
	}
	lyt := r.sheet.layout
	if lyt == nil {
		lyt = layout.NoticeHeaderData{}
	}
	dataStart, err := validateDataStartRow(lyt)
	if err != nil {
		return nil, nil, err
	}
	rows, err := r.sheet.wb.getRowsLocked(r.sheet.name)
	if err != nil {
		return nil, nil, fmt.Errorf("read: get rows: %w", err)
	}
	res := newResult(r.sheet.name, lyt)
	if err := r.checkNotice(rows, lyt, res); err != nil {
		return nil, res, err
	}
	headerStart, headerEnd := lyt.HeaderRows()
	headerRows, err := sliceRows(rows, headerStart, headerEnd)
	if err != nil {
		return nil, res, err
	}
	headerMap, err := lyt.ResolveHeaders(headerRows)
	if err != nil {
		return nil, res, fmt.Errorf("read: resolve headers: %w", err)
	}
	mapping, err := bind.MatchColumns(sc, headerMap)
	if err != nil {
		return nil, res, fmt.Errorf("read: %w", err)
	}
	res.setHeaders(mapping.Headers)
	if err := ctx.Err(); err != nil {
		return nil, res, err
	}
	var out []T
	for i := dataStart - 1; i < len(rows); i++ {
		if err := ctx.Err(); err != nil {
			return out, res, err
		}
		cells := rows[i]
		if isEmptyRow(cells) {
			continue
		}
		rowNum := i + 1
		row, err := bind.BindRow[T](mapping, cells)
		if err != nil {
			res.addError(rowNum, cells, err.Error())
			if r.failFast {
				return out, res, err
			}
			continue
		}
		for _, v := range r.validators {
			if isNilInterface(v) {
				continue
			}
			if err := v.Validate(validatorArg(&row)); err != nil {
				res.addError(rowNum, cells, err.Error())
				if r.failFast {
					return out, res, err
				}
				goto nextRow
			}
		}
		out = append(out, row)
	nextRow:
	}
	if err := ctx.Err(); err != nil {
		return out, res, err
	}
	res.markComplete()

	return out, res, nil
}

// Each invokes fn for each successfully bound and validated row.
//
// Each is not streaming input: it loads the whole sheet with GetRows, builds the
// job list, then dispatches callbacks. Concurrency limits only in-flight tasks;
// memory grows with sheet size. Callback errors are recorded in Result unless
// FailFast is enabled. A nil fn skips callbacks while still binding/validating rows.
// After the workers finish, Each returns the errgroup Wait error first and then
// checks the parent context so cancellation from the final callback is reported.
func (r *ReadBuilder[T]) Each(ctx context.Context, fn func(Context, T) error, opts ...EachOption) (*Result, error) {
	if r == nil {
		return nil, fmt.Errorf("read: nil read builder")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cfg := applyReadOptions(opts)
	cfg.concurrency = resolveConcurrency(cfg, r.concurrency)
	if r.failFast {
		cfg.failFast = true
	}

	sc, err := r.schemaForRead()
	if err != nil {
		return nil, err
	}

	lyt := r.sheet.layout
	if lyt == nil {
		lyt = layout.NoticeHeaderData{}
	}
	dataStart, err := validateDataStartRow(lyt)
	if err != nil {
		return nil, err
	}

	rows, err := r.sheet.wb.getRowsLocked(r.sheet.name)
	if err != nil {
		return nil, fmt.Errorf("read: get rows: %w", err)
	}

	res := newResult(r.sheet.name, lyt)

	if err := r.checkNotice(rows, lyt, res); err != nil {
		return res, err
	}

	headerStart, headerEnd := lyt.HeaderRows()
	headerRows, err := sliceRows(rows, headerStart, headerEnd)
	if err != nil {
		return res, err
	}
	headerMap, err := lyt.ResolveHeaders(headerRows)
	if err != nil {
		return res, fmt.Errorf("read: resolve headers: %w", err)
	}

	mapping, err := bind.MatchColumns(sc, headerMap)
	if err != nil {
		return res, fmt.Errorf("read: %w", err)
	}
	res.setHeaders(mapping.Headers)

	type job struct {
		rowNum int
		cells  []string
	}
	var jobs []job
	for i := dataStart - 1; i < len(rows); i++ {
		cells := rows[i]
		if isEmptyRow(cells) {
			continue
		}
		jobs = append(jobs, job{rowNum: i + 1, cells: cells})
	}

	var mu sync.Mutex
	eg, egCtx := errgroup.WithContext(ctx)
	// Always set a limit: errgroup's zero value is unlimited concurrency.
	eg.SetLimit(cfg.concurrency)

	for _, j := range jobs {
		j := j
		eg.Go(func() error {
			if err := egCtx.Err(); err != nil {
				return err
			}
			row, err := bind.BindRow[T](mapping, j.cells)
			if err != nil {
				mu.Lock()
				res.addError(j.rowNum, j.cells, err.Error())
				mu.Unlock()
				if cfg.failFast {
					return err
				}

				return nil
			}
			for _, v := range r.validators {
				if isNilInterface(v) {
					continue
				}
				if err := v.Validate(validatorArg(&row)); err != nil {
					mu.Lock()
					res.addError(j.rowNum, j.cells, err.Error())
					mu.Unlock()
					if cfg.failFast {
						return err
					}

					return nil
				}
			}
			if fn == nil {
				return nil
			}
			if err := fn(WithRow(egCtx, j.rowNum), row); err != nil {
				mu.Lock()
				res.addError(j.rowNum, j.cells, err.Error())
				mu.Unlock()
				if cfg.failFast {
					return err
				}
			}

			return nil
		})
	}

	if err := eg.Wait(); err != nil {
		return res, err
	}
	// errgroup cancels its derived context when Wait returns, so check the parent
	// context to report cancellation triggered by the final callback.
	if err := ctx.Err(); err != nil {
		return res, err
	}
	res.markComplete()

	return res, nil
}

// EachMap maps each row to M before invoking the callback.
// Nil r, mapFn or fn return an error before any work starts. It reuses Each's
// completion, cancellation and FailFast semantics.
func EachMap[T, M any](r *ReadBuilder[T], ctx context.Context, mapFn func(T) (M, error), fn func(Context, M) error, opts ...EachOption) (*Result, error) {
	if r == nil {
		return nil, fmt.Errorf("eachmap: nil read builder")
	}
	if mapFn == nil {
		return nil, fmt.Errorf("eachmap: nil mapper")
	}
	if fn == nil {
		return nil, fmt.Errorf("eachmap: nil callback")
	}

	return r.Each(ctx, func(c Context, row T) error {
		mapped, err := mapFn(row)
		if err != nil {
			return err
		}

		return fn(c, mapped)
	}, opts...)
}

// validatorArg returns *Row for both T=Row and T=*Row while keeping the pointer
// backed by the original row variable so validator mutations are visible.
func validatorArg[T any](row *T) any {
	v := reflect.ValueOf(row).Elem()
	if v.Kind() == reflect.Ptr {
		return v.Interface()
	}

	return row
}

func (r *ReadBuilder[T]) schemaForRead() (schema.Schema, error) {
	if r == nil {
		return schema.Schema{}, fmt.Errorf("read: nil read builder")
	}
	if r.sheet == nil {
		return schema.Schema{}, fmt.Errorf("read: nil sheet")
	}
	if r.sheet.wb == nil {
		return schema.Schema{}, fmt.Errorf("read: nil workbook")
	}
	if err := r.sheet.schemaValidationError(); err != nil {
		return schema.Schema{}, fmt.Errorf("read: %w", err)
	}
	if r.sheet.schema != nil {
		return r.sheet.schema.Clone(), nil
	}
	var zero T

	return schema.New(zero)
}

func (r *ReadBuilder[T]) checkNotice(rows [][]string, lyt layout.Layout, res *Result) error {
	noticeRow, ok := lyt.NoticeRow()
	if !ok {
		return nil
	}
	if noticeRow < 1 || noticeRow > len(rows) {
		if r.sheet.notice != "" {
			return fmt.Errorf("read: missing notice row")
		}

		return nil
	}
	text := strings.TrimSpace(joinRow(rows[noticeRow-1]))
	res.setNotice(text)
	if r.sheet.notice != "" && text != r.sheet.notice {
		return fmt.Errorf("read: notice mismatch: got %q want %q", text, r.sheet.notice)
	}

	return nil
}

func sliceRows(rows [][]string, start, end int) ([][]string, error) {
	if start < 1 || end < start {
		return nil, fmt.Errorf("read: invalid header row range %d-%d", start, end)
	}
	if end > len(rows) {
		return nil, fmt.Errorf("read: header rows out of range")
	}

	return rows[start-1 : end], nil
}

func validateDataStartRow(lyt layout.Layout) (int, error) {
	dataStart := lyt.DataStartRow()
	if dataStart <= 0 {
		return 0, fmt.Errorf("read: invalid layout data start row %d (must be >= 1)", dataStart)
	}

	return dataStart, nil
}

func isEmptyRow(cells []string) bool {
	for _, c := range cells {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}

	return true
}

func joinRow(cells []string) string {
	return strings.TrimSpace(strings.Join(cells, ""))
}

// SetConcurrency sets default concurrency for Each (can be overridden by option).
func (r *ReadBuilder[T]) SetConcurrency(n int) *ReadBuilder[T] {
	if r == nil {
		return nil
	}
	if n < 1 {
		n = 1
	}
	r.concurrency = n

	return r
}

// SetFailFast enables fail-fast mode for this builder.
func (r *ReadBuilder[T]) SetFailFast() *ReadBuilder[T] {
	if r == nil {
		return nil
	}
	r.failFast = true

	return r
}
