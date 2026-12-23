## Excelizex is a simple Excel library

English | [中文](README.md)

Module: `github.com/cyclonevox/excelizex`. Requires Go 1.22+ (generics). Built on [excelize](https://github.com/qax-os/excelize).

The hard part of business Excel import/export is rarely reading cells. You already have DTOs with tags, validation, and maybe nested fields; Excel only gives you strings. This library binds those DTOs, converts values, runs your validator, and calls your service.

```bash
go get github.com/cyclonevox/excelizex
```

```go
import (
    "github.com/cyclonevox/excelizex"
    "github.com/cyclonevox/excelizex/layout"
)
```

The library does not parse `validate` tags. Implement `Validator` and plug in playground / validatorx / anything else. `Read[T](sheet)` and `Write[T](sheet)` are package-level generic functions; `Sheet` has no `.Read` / `.Write` methods (Go does not allow generic methods on types).

### Layout vs Schema

- **Schema**: logical columns (names, field paths, style names). It does not care which physical row is the header.
- **Layout**: physical shape (notice row, header rows, where data starts).

Built-in layouts:

- `layout.NoticeHeaderData`: notice, header, then data (default)
- `layout.HeaderData`: header then data, no notice row
- `layout.Stacked`: multi-row headers; the last non-empty cell in each column is the bound name
- `layout.Grouped`: group title row + leaf headers (merged on write)

Dynamic extra columns: `map[string]string` (or a named string-keyed string map type) with `excel:",extend"`, plus `Extend("语文", "数学")` for column order. Explicit, inferred and Stream headers share one validation rule: blank headers, leading/trailing whitespace, duplicates and collisions with schema columns fail before the sheet is changed. The `notice` field may live inside inline nested structs; a nil inline pointer yields an empty notice, and explicit `WithNotice` wins.

Large exports: `Stream(func(yield func(T) error) error { ... })` (not together with `Rows` / `Template`). The source is consumed once; without an explicit `WithNotice`, the first row's `notice` field supplies the notice text (explicit `WithNotice` wins), and an empty stream still writes headers.

Multi-level dropdowns: `Cascade("市", "省", map[string][]string{"浙江": {"杭州", "宁波"}})`. Parent values must be valid Excel defined names (no spaces). Each cascade group gets its own stable defined names, generated together with the child `INDIRECT` formulas; each column gets exactly one validation, even when two groups share parent values. Name conflicts are isolated per worksheet scope (other sheets' local names do not block the target sheet) and checked case-insensitively for the target sheet and names generated in the same Apply. Invalid columns, options, names or existing-name conflicts fail before the target sheet is modified.

### Write a template or export rows

```go
const noticeText = "请填写信息" // shared by template export and import validation

type Row struct {
    Name  string `excel:"姓名" validate:"required"`
    Age   int    `excel:"年龄"`
    Grade int    `excel:"等级"`
}

func (r *Row) ExcelGrade(raw string) error {
    switch raw {
    case "A":
        r.Grade = 1
    case "B":
        r.Grade = 2
    default:
        return fmt.Errorf("unknown grade %q", raw)
    }
    return nil
}

func (r *Row) ExcelExportGrade() (string, error) {
    switch r.Grade {
    case 1:
        return "A", nil
    case 2:
        return "B", nil
    default:
        return "", fmt.Errorf("unknown grade %d", r.Grade)
    }
}

wb := excelizex.New()
defer wb.Close()

err := excelizex.Write[Row](wb.Sheet("导入").
    WithLayout(layout.NoticeHeaderData{}).
    WithNotice(noticeText)).
    Dropdown("等级", []string{"A", "B"}).
    Rows(rows...).
    Apply()

_ = wb.Save(out)
```

Use `Template()` instead of `Rows(...)` to ship an empty form. `Apply()` rebuilds the sheet, so a second apply does not leave leftover data rows. `Rows(...)` appends to the builder: reusing the same builder for another `Rows(...)` + `Apply()` writes both batches (create a new builder to replace a batch). Helper sheets and cascade names carry persisted ownership metadata tied to the full target sheet name; user sheets/names are preserved, and predictable ownership or definition conflicts fail before the target sheet is changed.

`time.Time` exports date-only `2006-01-02` by default; add a layout tag to keep time and offset:

```go
type EventRow struct {
    Date time.Time `excel:"日期"` // default: 2026-12-23
    At   time.Time `excel:"时间" time:"2006-01-02T15:04:05Z07:00"`
}
```

Nested structs flatten with `excel:",inline"`.

### Read and bind to business code

```go
wb, err := excelizex.Open(f)
if err != nil {
    return err
}
defer wb.Close()

rows, res, err := excelizex.Read[Row](wb.Sheet("导入").
    WithLayout(layout.NoticeHeaderData{}).
    WithNotice(noticeText)).
    Validate(myValidator).
    Collect(ctx)
```

Or process rows into a service with optional concurrency. This is not streaming I/O: `Each` / `EachMap` load the whole sheet via `GetRows`, build the job list, then dispatch callbacks; concurrency only limits in-flight tasks, so memory grows with sheet size. (True streaming is export-side `Stream` with excelize StreamWriter.)

```go
res, err := excelizex.Read[Row](wb.Sheet("导入").WithLayout(layout.NoticeHeaderData{})).
    Validate(myValidator).
    Each(ctx, func(ctx excelizex.Context, row Row) error {
        return svc.Create(ctx, row)
    }, excelizex.Concurrency(8))
if err != nil {
    return err // read/FailFast/cancellation errors
}
if res.HasErrors() {
    // Callback/row errors are recorded in res.Errors(); the top-level err may be nil.
    // Check err first and HasErrors before producing any return file.
}
```

Failed rows: `res.Errors()` returns deep copies; `wb.WriteErrors(res)` gives users a file they can fix. `WriteErrors` refuses partial results from FailFast aborts or context cancellation before deleting any data rows. It updates an existing error column in place (keeping columns to its right), or appends only a leaf-header error cell, preserving notice rows, merges and upper header rows.

### Field conversion

Common types (string / number / bool / time) convert automatically. Business enums belong on the DTO:

- Faster: `ExcelField(header, raw)` / `ExcelExportField(header)`
- Shorter: `ExcelGrade(raw)` / `ExcelExportGrade()`

The dropdown options must match the conversion hook (for example `A`/`B` above), otherwise filling `A` into an `int` field fails conversion.

### Notes

- Sheet names are required.
- Validators always receive `*Row` (including when reading `Read[*Row]`); code that relied on `**Row` needs to adjust. Validator mutations are visible to results and callbacks.
- `Each`/`EachMap` default to concurrency 1; nil mapper/callback arguments to `EachMap` return an explicit error before work starts. `Each` still allows a nil callback. `File()` returns the raw `*excelize.File` **without** the library lock.
- `Open(r)` does not close `r`. Close `*os.File` yourself, and `wb.Close()` when done.
- Dependencies stay at excelize v2.9.0 on Go 1.22 in this branch. Upstream v2.9.0 has known security advisories; v2.11.1 requires Go 1.26.0, so upgrading is a separate decision that must update CI and the supported Go range. This branch does not upgrade dependencies and does not claim the risk is fixed.
- Runnable examples: [`examples/enrollment`](examples/enrollment) (template → dirty import → enroll → fix → export), [`examples/scores`](examples/scores) (grouped headers, extend columns, cascade dropdowns, stream export). Godoc examples: [`example_test.go`](example_test.go).

### Local verification

Run `.agents/skills/verify-excelizex/verify all` at the repository root for Go checks, race detection and saved workbook checks. This requires Bash, CGO and a C compiler. The runner prints a separate directory for each run's logs and workbooks. See the [feature map](.agents/skills/verify-excelizex/features/README.md) for focused checks such as `.agents/skills/verify-excelizex/verify repair`.

Run `.agents/skills/verify-excelizex-formal/check` to explore bounded TLA+ models of companion sheet ownership, interrupted scans and error rewrites, and workbook closure. The runner also exercises the Go API and requires Python 3.9+ and Java 11+. See [formal verification](.agents/skills/verify-excelizex-formal/SKILL.md) for bounds, tool versions and fault injection.

### Previous API

Docs for the older API: [README_ENG_v1.md](README_ENG_v1.md). Source is at git tag [`v1.5.7`](https://github.com/cyclonevox/excelizex/tree/v1.5.7):

```bash
go get github.com/cyclonevox/excelizex@v1.5.7
```

It is not maintained on this branch and there is no compatibility layer.

The full walkthrough (styles, `EachMap`, conversion priority, protection) is in the [Chinese README](README.md).
