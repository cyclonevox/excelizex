# Excelizex

Typed Excel reader and writer built on [excelize](https://github.com/xuri/excelize). Define columns with struct tags, bind rows by header name, and generate templates, validate rows, write failed rows back with an error column, build multi-row headers, dropdowns and cascades, apply styles, and stream large exports.

English | [中文](README.md)

## Install

Requires Go 1.22+.

```bash
go get github.com/cyclonevox/excelizex
```

```go
import (
    "github.com/cyclonevox/excelizex"
    "github.com/cyclonevox/excelizex/layout"
)
```

`Read[T]` and `Write[T]` are package-level generic functions, called as `excelizex.Read[T](sheet)` and `excelizex.Write[T](sheet)`. Go does not allow generic methods, so `Sheet` has no `.Read` / `.Write` methods. The library does not parse `validate` tags; connect your validator through the `Validator` interface.

## Sheets, Schema and Layout

A workbook contains one or more sheets. Reading and writing start with `wb.Sheet(name)`, which requires the target sheet name.

- Schema describes logical columns: header names, field paths, style names, and `excel` / `time` tags. It stores `validate` tags as strings and does not execute them. `Write[T]` / `Read[T]` build it from the tags on `T`; `WithSchema(sc)` passes an explicit schema.
- Layout describes physical rows: the notice row, header rows, the first data row, and how header rows resolve to column names. Reading and writing share the same layout.

Built-in layouts:

| Layout | Notice row | Header rows | First data row |
| --- | --- | --- | --- |
| `layout.NoticeHeaderData{}` (default) | Row 1 | Row 2 | Row 3 |
| `layout.HeaderData{}` | None | Row 1 | Row 2 |
| `layout.Stacked{Count: n, HasNotice: bool}` | Row 1 when `HasNotice` is true | `n` rows after the notice row (`n=0` means 2) | Row after headers |
| `layout.Grouped{HasNotice: bool, Groups: []layout.Group}` | Row 1 when `HasNotice` is true | Group title row + leaf header row | Row after headers |

`Stacked` uses the last non-empty cell in each column as its header name and suits files produced elsewhere with stacked headers. `Grouped` merges group title cells according to `Group.Span` on write; columns beyond the defined groups receive leaf headers only.

Implement `layout.Layout` (`NoticeRow`, `HeaderRows`, `DataStartRow`, `ResolveHeaders`, `RenderHeaders`) for other shapes. Implement `layout.Merger` as well when the layout writes merged header cells.

### New, Open and Close

- `New()` creates a blank workbook with excelize's default `Sheet1`. When you write to another sheet name and `Sheet1` is still empty, `Apply` deletes `Sheet1`. `Open()` never deletes sheets automatically.
- `Open(r io.Reader, opts ...OpenOption)` does not close `r`; close `*os.File` yourself and call `wb.Close()` when finished.
- For untrusted uploads, pass `WithUnzipSizeLimit(n int64)` or `WithUnzipXMLSizeLimit(n int64)` to `Open`.

## Writing

Example DTO:

```go
type Row struct {
    Name  string `excel:"姓名" validate:"required"`
    Age   int    `excel:"年龄"`
    Grade int    `excel:"等级"`
}

func (r *Row) ExcelGrade(raw string) error {
    g, err := grade.Parse(raw)
    if err != nil {
        return err
    }
    r.Grade = int(g)
    return nil
}

func (r *Row) ExcelExportGrade() (string, error) {
    return grade.Format(r.Grade)
}
```

Write a template or rows:

```go
const noticeText = "请填写信息"

wb := excelizex.New()
defer wb.Close()

err := excelizex.Write[Row](wb.Sheet("导入").
    WithLayout(layout.NoticeHeaderData{}).
    WithNotice(noticeText)).
    Dropdown("等级", []string{"A", "B"}).
    Protect("secret").
    Rows(rows...).
    Apply()
```

Use `Template()` instead of `Rows(...)` for a header and notice only:

```go
err := excelizex.Write[Row](wb.Sheet("导入").
    WithLayout(layout.NoticeHeaderData{}).
    WithNotice(noticeText)).
    Template().
    Apply()
```

`Rows(...)` appends to the builder. Calling `Rows(...)` and `Apply()` multiple times on the same builder writes all accumulated rows every time; create a new builder to replace a batch. `Apply()` clears the target sheet's previous data rows, data validations, and library-owned companion objects, then writes the new notice, headers, and data. Predictable configuration conflicts (extra headers, dropdown/cascade definitions, companion sheet ownership, defined names) fail before the target sheet is modified. Errors from a `Stream` callback or from write operations may leave partial output.

The library stores persisted ownership metadata on companion sheets (`*_opts` / `*_tree`) and cascade defined names, tied to the full target sheet name. User sheets and defined names with the same names are preserved when the companion objects are not needed. If the library needs a name it cannot prove it owns, it returns an error before modifying the target sheet. Repeated `Apply` calls and workbooks reopened after saving clean up only library-owned objects.

Save with `wb.Save(w)`. Use `wb.File()` for the raw `*excelize.File`; see [Concurrency and resources](#concurrency-and-resources). `Protect(password)` enables worksheet protection and does nothing when `password` is empty.

### Dynamic columns and Extend

Add a `map[string]string` field (or a named map type with string key and value types, optionally a pointer) tagged `excel:",extend"`:

```go
type ScoreRow struct {
    Name  string            `excel:"姓名"`
    Extra map[string]string `excel:",extend"`
}

err := excelizex.Write[ScoreRow](wb.Sheet("成绩").WithLayout(layout.HeaderData{})).
    Extend("语文", "数学").
    Rows(ScoreRow{Name: "张三", Extra: map[string]string{"语文": "90", "数学": "80"}}).
    Apply()
```

`Extend(...)` sets the order of extra columns. On read, columns outside the schema go into `Extra` when an extend field exists; otherwise they are ignored. On write, without `Extend(...)` the library reads keys from each row's extend map in sorted key order per row and adds new headers in first-seen order. `Stream` cannot scan keys ahead of time, so extra columns require an explicit `Extend(...)` call.

Explicit `Extend(...)` headers and inferred headers are validated before the target sheet changes: blank names, leading or trailing whitespace, collisions with schema columns, and duplicates return an error.

### Streaming

Use `Stream` for large exports:

```go
err := excelizex.Write[ScoreRow](wb.Sheet("成绩").WithLayout(layout.HeaderData{})).
    Extend("语文", "数学").
    Stream(func(yield func(ScoreRow) error) error {
        for _, row := range src {
            if err := yield(row); err != nil {
                return err
            }
        }
        return nil
    }).
    Apply()
```

`Stream` cannot be combined with `Rows` or `Template`. Each `Apply` calls the callback once and writes rows through `yield`; an empty stream still writes headers. `Apply` holds the workbook lock while `yield` runs, so do not call other methods on the same `Workbook` from inside the callback.

Without an explicit `WithNotice`, `Rows` takes the notice text from the first row and `Stream` takes it from the first yielded row, reading the `excel:"notice"` field. Inline paths are supported; a nil inline pointer yields an empty notice. An explicit `WithNotice` takes precedence. No notice cell is written when there is no notice text.

### Dropdowns and cascades

`Dropdown(header, options)` adds a single-column list validation. `Cascade(child, parent, tree)` builds two-level or chained dropdowns: the child column uses an `INDIRECT` validation, parent-to-child options live in a hidden `_tree` companion sheet, and worksheet-scoped defined names connect them.

```go
type RegionRow struct {
    Name     string `excel:"姓名"`
    Province string `excel:"省"`
    City     string `excel:"市"`
}

err := excelizex.Write[RegionRow](wb.Sheet("导入").WithLayout(layout.HeaderData{})).
    Cascade("市", "省", map[string][]string{
        "浙江": {"杭州", "宁波"},
        "江苏": {"南京", "苏州"},
    }).
    Template().
    Apply()
```

Parent values must be valid Excel defined names: at most 255 characters, starting with a letter, underscore, or backslash, followed by letters, digits, dots, underscores, or backslashes, with no spaces and not looking like a cell reference such as `A1` or `R1C1`. Chain another `Cascade` call for a third level.

Each cascade group gets stable defined names (`excelizex_c<group>_<parent value>`), generated together with the child `INDIRECT` formulas, and each column gets one validation. Two groups with the same parent values do not collide. Conflicts are scoped per worksheet (local names on other sheets do not block the target sheet) and checked case-insensitively for the target sheet and names generated in the same `Apply`.

When the parent has no explicit `Dropdown` and is not a child in another cascade, the library adds a single-level dropdown for the root parent with the sorted keys from `tree`. An explicit `Dropdown` overrides that automatic root dropdown. Adding `Dropdown` to a column that is already a cascade child returns an error. Unknown columns, empty options, invalid parent values, duplicate child columns or dropdowns, and ownership or name conflicts fail before the target sheet is modified.

### Inline structs and grouped headers

Flatten nested structs with `excel:",inline"`:

```go
type Address struct {
    City   string `excel:"城市"`
    Street string `excel:"街道"`
}

type Row struct {
    Name string  `excel:"姓名"`
    Addr Address `excel:",inline"`
}
```

Anonymous embedded fields keep their full field paths to separate same-named fields; a top-level field with the same name shadows the embedded one. A nil inline pointer exports empty cells without allocating the branch.

Use `layout.Grouped` for grouped headers. `Group.Span` assigns columns in order; any remaining columns receive leaf headers only:

```go
type GroupRow struct {
    Name    string `excel:"姓名"`
    Age     int    `excel:"年龄"`
    Chinese int    `excel:"语文"`
    Math    int    `excel:"数学"`
}

lyt := layout.Grouped{
    HasNotice: true,
    Groups: []layout.Group{
        {Title: "基本信息", Span: 2},
        {Title: "成绩", Span: 2},
    },
}

err := excelizex.Write[GroupRow](wb.Sheet("导入").
    WithLayout(lyt).
    WithNotice("请填写")).
    Rows(rows...).
    Apply()
```

For multi-row headers on read, use `layout.Stacked` (two header rows by default) with `HasNotice: true` when a notice row is present.

## Reading

`Open` accepts any `io.Reader`. Columns are matched by header name, so their order can differ. A missing schema column or a duplicate header returns an error; empty rows are skipped.

```go
f, err := os.Open("import.xlsx")
if err != nil {
    return err
}
defer f.Close()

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

### Collect

`Collect(ctx)` reads data rows sequentially and returns the bound rows, a `*Result`, and a top-level error. Row-level bind or validation failures are recorded in `res.Errors()` and usually leave the top-level error nil. Schema, header, or notice errors, `FailFast` aborts, and context cancellation return a top-level error.

`Result` fields and methods:

- `res.Notice`: actual notice row text; `res.Headers`: resolved headers.
- `res.Errors()`: `[]RowError` with fields `Row` (Excel row number), `RawCells`, and `Messages`, stably sorted by row and returned as a deep copy.
- `res.HasErrors()` and `res.Complete()`: whether row errors exist, and whether every data row was scanned to normal completion.
- `WithNotice("...")` checks the notice row text on read. With a layout that defines a notice row, setting `WithNotice` returns `read: missing notice row` when the row is absent and `read: notice mismatch: ...` when the text differs; without it, the notice text is recorded in `res.Notice`. The `excel:"notice"` tag does not trigger read validation.

### Each and EachMap

Use `Each` to hand rows to business code, optionally with concurrency:

```go
res, err := excelizex.Read[Row](wb.Sheet("导入").
    WithLayout(layout.NoticeHeaderData{})).
    Validate(myValidator).
    Each(ctx, func(ctx excelizex.Context, row Row) error {
        return svc.Create(ctx, row)
    }, excelizex.Concurrency(8))
if err != nil {
    return err
}
if res.HasErrors() {
    for _, rowErr := range res.Errors() {
        log.Printf("row %d: %v", rowErr.Row, rowErr.Messages)
    }
}
```

`Each` defaults to concurrency 1. `SetConcurrency(n)` sets the builder default; the `Concurrency(n)` option overrides it, and values below 1 are treated as 1. `Each` accepts a nil callback and then only binds and validates rows. The callback receives an `excelizex.Context` embedding `context.Context`, with `Context.Row` holding the 1-based Excel row number.

Callback, bind, and validation errors go into `res.Errors()` and usually leave the top-level error nil. With `FailFast`, the first error stops the work and is returned as the top-level error; context cancellation returns the context error. A `Result` whose scan did not finish normally cannot be passed to `WriteErrors`.

`Each` and `EachMap` are not streaming readers. They load the whole sheet through `GetRows`, build the job list, and then run callbacks. Concurrency limits only in-flight tasks; memory use still grows with the sheet size.

`EachMap` is a package-level generic function that maps each row to a business command before invoking the callback:

```go
res, err := excelizex.EachMap(
    excelizex.Read[Row](wb.Sheet("导入")).Validate(myValidator),
    ctx,
    func(row Row) (Command, error) { return toCommand(row) },
    func(ctx excelizex.Context, cmd Command) error { return svc.Create(ctx, cmd) },
    excelizex.Concurrency(8),
)
```

`EachMap` reuses `Each`'s completion, cancellation, and `FailFast` behavior. A nil builder, mapper, or callback returns an error before work starts.

### WriteErrors

`wb.WriteErrors(res)` rewrites the target sheet's data area with only failed rows and an error column headed `错误原因`:

- A nil `res` or a result with no row errors returns nil without changing the sheet.
- A result with `res.Complete() == false` returns an error before deleting any data rows; partial results from `FailFast` aborts or context cancellation are rejected.
- An existing error column is updated at its actual column index, preserving columns to its right. Otherwise the error column is appended at the end, with only the leaf header cell written for multi-row or grouped headers.
- Notice rows, existing merged cells, and upper header rows are preserved. Multiple messages for a failed row are joined with `"; "`.

## Struct tag reference

| Tag | Syntax | Behavior |
| --- | --- | --- |
| Column header | `excel:"姓名"` | Binds to that header name |
| Ignored field | `excel:"-"` | Excluded from read and write |
| Notice field | `excel:"notice"` | On write, supplies the notice text from the first row (or first streamed row); use `WithNotice` to check notice text on read |
| Validation tag | `validate:"required"` | Stored by schema; interpreted by your validator, not the library |
| Inline flattening | `excel:",inline"` | Flattens nested structs; anonymous embedding keeps full field paths and supports same names and shadowing |
| Dynamic columns | `excel:",extend"` | `map[string]string` or a named string-keyed string map type; legacy `excel:"extend"` is also accepted |
| Time layout | `time:"2006-01-02T15:04:05Z07:00"` | Layout for reading and writing `time.Time`; write default is `2006-01-02` |

## Styles

The `style` tag uses a comma to separate two roles: the first part applies to header rows, the second to the data area. Within a role, join style names with `+`. For example, `style:"header-red,body"` uses `header-red` for headers and `body` for data cells. The notice row uses the `notice` style by default.

| Style name | Default definition |
| --- | --- |
| `notice` | Red bold text, wrapped, locked |
| `header` / `header-red` | Bold and locked; `header-red` is red bold |
| `body` / `body-blue` | Text format and unlocked; `body-blue` has a light blue fill |
| `locked` / `unlocked` | Locked or unlocked only |

Create custom styles with `style.New(name, &excelize.Style{...})` and register them with `wb.RegisterStyle(s)`.

## Field conversion

Cell values arrive as strings. The library converts common types (string, numbers, bool, time). A non-zero `time.Time` writes the date `2006-01-02` by default and a zero value writes an empty cell. Use a `time` tag to keep time and offset:

```go
type EventRow struct {
    Date time.Time `excel:"日期"`
    At   time.Time `excel:"时间" time:"2006-01-02T15:04:05Z07:00"`
}
```

Business enums and special formats belong on DTO methods. The library exports two catch-all interfaces:

```go
type ExcelFieldImporter interface {
    ExcelField(header, raw string) (handled bool, err error)
}

type ExcelFieldExporter interface {
    ExcelExportField(header string) (val string, handled bool, err error)
}
```

The library asserts these interfaces and calls them directly, without reflective `Call`:

```go
func (r *Row) ExcelField(header, raw string) (bool, error) {
    switch header {
    case "等级":
        g, err := grade.Parse(raw)
        if err != nil {
            return true, err
        }
        r.Grade = int(g)
        return true, nil
    default:
        return false, nil
    }
}

func (r *Row) ExcelExportField(header string) (string, bool, error) {
    if header != "等级" {
        return "", false, nil
    }
    s, err := grade.Format(r.Grade)
    return s, true, err
}
```

Per-field methods are named after the last field-path segment and use reflection:

```go
func (r *Row) ExcelGrade(raw string) error       { ... } // read
func (r *Row) ExcelExportGrade() (string, error) { ... } // write
```

Conversion priority:

- Read: `Excel{Field}` → `ExcelField` → `time.Time` (using the `time` tag or built-in layouts) → other `TextUnmarshaler` → built-in conversion.
- Write: `ExcelExport{Field}` → `ExcelExportField` → `time.Time` (using the `time` tag, default `2006-01-02`) → other `TextMarshaler` → built-in conversion.

Compare both approaches with the benchmark for 5 converted fields:

```bash
go test ./bind/ -bench='BenchmarkBindRow_|BenchmarkExportRow_' -benchmem
```

Logic used once in business code can also stay in an `Each` callback or after `Collect` instead of on the DTO.

## Validation

The library provides only the `Validator` hook and does not parse validation tags:

```go
type Validator interface {
    Validate(row any) error
}
```

`Validate(row any)` runs after binding each row and before `Collect` collects results or `Each` invokes the business callback. It always receives a pointer to the bound struct (`*Row`); reading `Read[*Row]` also passes `*Row`, not `**Row`. Field mutations made by the validator are visible in `Collect` results and `Each` callbacks.

```go
type rowValidator struct{ v *validator.Validate }

func (r rowValidator) Validate(row any) error {
    return r.v.Struct(row)
}

// Read[T](...).Validate(rowValidator{v: validator.New()}).Collect(ctx)
```

Tags such as `validate:"required"` or `validate:"len=18"` on the DTO are interpreted by the validation library in your project, such as go-playground/validator.

## Concurrency and resources

- Library methods on `Workbook` (`Save`, `Close`, `Apply`, read operations, `WriteErrors`) share one mutex and serialize access. They can be called concurrently, including alongside `Each`.
- `File()` returns the raw `*excelize.File` without the library lock. Do not use it concurrently with library methods on the same workbook.
- `Apply` holds the lock while `yield` runs in `Stream`. `Each` callbacks run after `GetRows` finishes and do not hold that lock.
- `Each` and `EachMap` default to concurrency 1; `Concurrency(n)` limits in-flight tasks and does not stream input.
- `Open` supports `WithUnzipSizeLimit(n int64)` and `WithUnzipXMLSizeLimit(n int64)`.

## Dependencies

The module requires Go 1.22+. It pins excelize `v2.9.0` and directly requires `go-playground/validator/v10` (used by tests and examples) and `golang.org/x/sync`.

Upstream excelize raises its Go requirement over time: `v2.9.1` requires Go 1.23.0, `v2.10.0` requires Go 1.24.0, `v2.11.0` requires Go 1.25.0, and `v2.11.1` requires Go 1.26.0. `v2.9.0` is affected by multiple published security advisories; fixes are spread across `v2.11.0` and `v2.11.1`. The repository does not currently upgrade the dependency and does not claim those risks are fixed; an upgrade must update `go.mod`, CI, and the minimum Go version in the docs.

## Examples

[`examples/enrollment`](examples/enrollment) runs a full enrollment import flow: template distribution, a filled form with mistakes, validated import, failing rows returned with an error column, fixes, re-import, and roster export:

```bash
go run ./examples/enrollment
```

[`examples/scores`](examples/scores) demonstrates grouped headers, dynamic subject columns with `excel:",extend"`, a grade-to-class two-level cascade, and a `Stream` summary export:

```bash
go run ./examples/scores
```

Both examples accept `-dir` and write to their own `out/` directory by default. See [`examples/README.md`](examples/README.md) for the generated files. Godoc examples live in [`example_test.go`](example_test.go), including `ExampleWrite_extend`, `ExampleWrite_stream`, `ExampleWrite_cascade`, and `ExampleWrite_grouped`.

## Local verification

Run from the repository root:

```bash
.agents/skills/verify-excelizex/verify all
```

This runs `go vet ./...`, `go test ./...`, `go test -race ./...`, checks the required test cases per feature, runs both examples, and checks the generated workbooks. It needs Bash and Go 1.22+; race detection needs CGO and a C compiler. The runner prints an evidence directory containing logs, generated workbooks, and `result.txt`.

For a focused run, use the [feature map](.agents/skills/verify-excelizex/features/README.md) to pick a mode. For example, `.agents/skills/verify-excelizex/verify repair` runs the repair test cases, the enrollment example, and the workbook check. `verify doctor` checks Go, the module, fixtures, and the CGO environment.

Bounded formal verification:

```bash
.agents/skills/verify-excelizex-formal/check
```

This runs TLC on three bounded models for companion sheet ownership, interrupted scans and error rewrites, and workbook shutdown (Companions, Scan, Lifetime), and checks the Go API against the same rules. It needs Python 3.9+, Java 11+, Go, and Git, and defaults to `GOTOOLCHAIN=go1.22.12`. The first run downloads `tla2tools.jar` for TLA+ v1.7.4 to `~/.cache/excelizex-formal` and verifies its SHA-256; offline runs can point `TLA2TOOLS` at the same jar. `--self-test` injects 10 faults first and confirms that both the models and the Go tests catch them. See [formal verification](.agents/skills/verify-excelizex-formal/SKILL.md) for bounds, tool versions, and fault injection.

## Previous API

Previous API docs: [README_ENG_v1.md](README_ENG_v1.md) (English) and [README_v1.md](README_v1.md) (Chinese). Source is frozen at git tag [`v1.5.7`](https://github.com/cyclonevox/excelizex/tree/v1.5.7):

```bash
go get github.com/cyclonevox/excelizex@v1.5.7
```

The previous API is not maintained and has no compatibility layer.
