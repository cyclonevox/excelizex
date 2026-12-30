# Excelizex

基于 [excelize](https://github.com/xuri/excelize) 的类型化 Excel 读写库。用结构体 tag 定义列，按表头名称绑定数据，支持模板写出、行级校验、错误列回写、多行表头、下拉与级联、样式和流式导出。

中文 | [English](README_ENG.md)

## 目录

- [安装](#安装)
- [Sheet、Schema 与 Layout](#sheetschema-与-layout)
- [写入](#写入)
- [读取](#读取)
- [字段 tag 参考](#字段-tag-参考)
- [样式](#样式)
- [字段转换](#字段转换)
- [字段校验](#字段校验)
- [并发与资源](#并发与资源)
- [依赖](#依赖)
- [示例](#示例)
- [本地验证](#本地验证)
- [旧版 API](#旧版-api)

## 安装

需要 Go 1.22+。

```bash
go get github.com/cyclonevox/excelizex
```

```go
import (
    "github.com/cyclonevox/excelizex"
    "github.com/cyclonevox/excelizex/layout"
)
```

`Read[T]` 和 `Write[T]` 是包级泛型函数，写作 `excelizex.Read[T](sheet)`、`excelizex.Write[T](sheet)`；Go 不支持泛型方法，`Sheet` 上没有 `.Read` / `.Write` 方法。库不解析 `validate` tag，校验通过 `Validator` 接口接入。

## Sheet、Schema 与 Layout

一个工作簿可以有多张 Sheet，读写都从 `wb.Sheet(name)` 开始，`name` 需要传入目标 Sheet 名。

- Schema 描述逻辑列：列名、字段路径、样式名和 `excel` / `time` 等 tag。`validate` tag 只作为字符串保存，库不执行。默认由 `Write[T]` / `Read[T]` 从 `T` 的 tag 生成，也可以用 `WithSchema(sc)` 显式传入。
- Layout 描述物理版式：提示行、表头行、数据起始行，以及如何把表头行解析成列名。读写共用同一个 Layout。

内置 Layout：

| Layout | 提示行 | 表头行 | 数据起始行 |
| --- | --- | --- | --- |
| `layout.NoticeHeaderData{}`（默认） | 第 1 行 | 第 2 行 | 第 3 行 |
| `layout.HeaderData{}` | 无 | 第 1 行 | 第 2 行 |
| `layout.Stacked{Count: n, HasNotice: bool}` | `HasNotice` 为 true 时第 1 行 | 从提示行之后开始共 `n` 行，`n=0` 时按 2 行 | 表头下一行 |
| `layout.Grouped{HasNotice: bool, Groups: []layout.Group}` | `HasNotice` 为 true 时第 1 行 | 分组标题行 + 列表头行 | 表头下一行 |

`Stacked` 按列取最后一个非空单元格作为列名，适合读取别人做好的多行表头。`Grouped` 在写出时按 `Group.Span` 合并分组标题格，未覆盖到的列只写列表头。

需要其他版式时实现 `layout.Layout`（`NoticeRow`、`HeaderRows`、`DataStartRow`、`ResolveHeaders`、`RenderHeaders`）；需要写出表头合并时再实现 `layout.Merger`。

### New、Open 与关闭

- `New()` 创建空白工作簿，excelize 会自带 `Sheet1`。当写入其他 Sheet 名且 `Sheet1` 仍为空时，`Apply` 会删除 `Sheet1`；`Open()` 打开已有文件时不会自动删除任何 Sheet。
- `Open(r io.Reader, opts ...OpenOption)` 不关闭 `r`，`*os.File` 由调用方关闭；工作簿用完调用 `wb.Close()`。
- 处理不可信上传时，可给 `Open` 传入 `WithUnzipSizeLimit(n int64)` 或 `WithUnzipXMLSizeLimit(n int64)`。

## 写入

以 `Row` 为例：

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

写出模板或数据：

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

只写模板时用 `Template()` 代替 `Rows(...)`：

```go
err := excelizex.Write[Row](wb.Sheet("导入").
    WithLayout(layout.NoticeHeaderData{}).
    WithNotice(noticeText)).
    Template().
    Apply()
```

`Rows(...)` 把行追加到 builder。同一个 builder 多次 `Rows(...)` 后再 `Apply()`，每次都会写入累计的全部行；需要替换整批数据时新建 builder。`Apply()` 会先清掉目标 Sheet 旧的数据行、数据验证和本库拥有的辅助对象，再重建提示、表头和本次数据。可预期的配置冲突（额外表头、下拉/级联定义、辅助表归属、定义名称）在修改目标 Sheet 前报错；`Stream` 回调错误或写入阶段的错误可能留下部分写入。

本库会为辅助表（`*_opts` / `*_tree`）和级联定义名称保存随文件持久化的归属标记，并绑定完整的目标 Sheet 名。不需要这些辅助对象时，用户自己的同名 Sheet 和定义名称不会被删除；需要占用但无法确认归属时，在修改目标 Sheet 前报错。重复 `Apply` 或保存后重新打开，都会按归属信息清理本库自己的辅助对象。

保存用 `wb.Save(w)`；需要直接操作底层对象时用 `wb.File()` 取 `*excelize.File`，注意[并发限制](#并发与资源)。`Protect(password)` 设置工作表保护，密码为空时不启用保护。

### 动态列与 Extend

列数随业务变化时，在 DTO 中增加 `excel:",extend"` 的 `map[string]string` 字段（或键值底层类型为 string 的命名 map 类型，可带指针）：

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

`Extend(...)` 指定追加列的顺序。读取时，表里多出来且不在 Schema 中的列会写入 `Extra`；如果没有 `extend` 字段，多余的列会被忽略。写出时如果不调用 `Extend`，库按数据行顺序逐行读取 `Extra` 的键（同一行内按键排序），新列按首次出现顺序追加。`Stream` 无法预扫描键，需要额外列时必须显式调用 `Extend(...)`。

显式 `Extend(...)` 与自动收集的键都会在修改目标 Sheet 前校验：空白、首尾空格、与 Schema 列同名或重复的列名都会报错。

### Stream

大批量导出使用 `Stream`：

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

`Stream` 不能和 `Rows` / `Template` 同时使用。每次 `Apply` 调用一次回调，回调通过 `yield` 逐行写出；空流仍会写出表头。`yield` 执行期间 `Apply` 持有工作簿锁，不要在同一回调里调用该 `Workbook` 的其他方法。

未显式传入 `WithNotice` 时，`Rows` 会从首行、`Stream` 会从首个 `yield` 的行读取 `excel:"notice"` 字段作为提示文案；支持 inline 嵌套完整路径，nil 内联指针视为空文案。显式 `WithNotice` 优先。没有提示文案时，不写提示行内容。

### 下拉与级联

`Dropdown(header, options)` 为单列添加下拉列表。`Cascade(child, parent, tree)` 生成两级或多级下拉：子列使用 `INDIRECT` 数据验证，父值到子值列表写入隐藏的 `_tree` 辅助表，并定义工作表作用域名称。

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

父列的值必须能作为 Excel 定义名称：不超过 255 个字符，首字符为字母、下划线或反斜杠，后续可为字母、数字、点、下划线或反斜杠，不能包含空格，也不能是单元格引用（如 `A1`、`R1C1`）。可以链式继续调用 `Cascade` 构造三级下拉。

每组级联生成独立的稳定定义名称（形如 `excelizex_c<组号>_<父值>`），定义名称和子列的 `INDIRECT` 公式同步生成，每列只生成一条数据验证；两组使用相同父值时名称也不会冲突。名称冲突按工作表作用域隔离检查，当前表和其他表的局部名称互不影响；当前表及同批生成的名称按不区分大小写检查。

未给父列显式设置 `Dropdown`，且父列不是其他级联的子列时，库会为根父列自动添加单级下拉，选项为 `tree` 中排序后的父键。显式 `Dropdown` 会覆盖根父列的自动下拉；对已经是级联子列的列再设置 `Dropdown` 会报错。未知列、空选项、非法父值、重复的子列或下拉以及归属/名称冲突都会在修改目标 Sheet 前报错。

### 嵌套结构与 Grouped 表头

嵌套结构体用 `excel:",inline"` 展平：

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

匿名嵌入字段会保留完整字段路径，以区分同名字段；最外层同名字段按遮蔽处理。inline 指针为 nil 时，写出对应列为空，且不会为该分支分配内存。

分组表头用 `layout.Grouped`，按 `Group.Span` 顺序分配列；Span 覆盖不到的剩余列只写列表头：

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

读取多行表头用 `layout.Stacked`，默认两行表头；带提示行时设置 `HasNotice: true`。

## 读取

`Open` 接受任意 `io.Reader`；读取按表头名称匹配，列顺序可以不同。缺少 Schema 中的列或表头重复会报错，空行会跳过。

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

`Collect(ctx)` 顺序读取全部数据行，返回成功绑定的行、`*Result` 和顶层错误。行级绑定或校验失败记录在 `res.Errors()` 中，顶层 `err` 通常为 nil；Schema/表头/提示行错误、`FailFast` 中止和 context 取消会通过顶层 `err` 返回。

`Result` 的字段和方法：

- `res.Notice`：实际提示行文本；`res.Headers`：解析出的表头。
- `res.Errors()`：`[]RowError`，每项包含 Excel 行号 `Row`、原始单元格 `RawCells` 和错误消息 `Messages`，按行号稳定排序并返回深拷贝。
- `res.HasErrors()`、`res.Complete()`：是否有行级错误，以及是否扫描完全部数据行。
- `WithNotice("...")` 在读取时核对提示行文本：使用带提示行的 Layout 时，设置后提示行缺失返回 `read: missing notice row`，文本不一致返回 `read: notice mismatch: ...`；未设置时只记录实际文本到 `res.Notice`。`excel:"notice"` tag 不会触发读取核对。

### Each 与 EachMap

需要逐行交给业务处理时使用 `Each`，可配合并发：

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
        log.Printf("第 %d 行: %v", rowErr.Row, rowErr.Messages)
    }
}
```

`Each` 默认并发为 1。`SetConcurrency(n)` 设置 builder 默认并发，`Concurrency(n)` 选项覆盖 builder 默认值；`n < 1` 按 1 处理。`Each` 允许传入 nil 回调，此时只做绑定和校验。回调拿到的 `excelizex.Context` 嵌入 `context.Context`，字段 `Row` 是从 1 开始的 Excel 行号。

`Each` 的错误语义：回调、绑定或校验错误写入 `res.Errors()`，顶层 `err` 通常为 nil；开启 `FailFast` 后遇到首个错误立即中止，顶层 `err` 返回该错误；context 取消返回 context 错误。未正常扫描完的 `Result` 不能用于 `WriteErrors`。

`Each` 和 `EachMap` 都不是流式读取：它们先用 `GetRows` 把整张表读入内存并建立任务列表，再调度回调，并发数只限制同时在执行的任务数，内存占用仍随表规模增长。

`EachMap` 是包级泛型函数，用于先把行映射成业务命令再执行回调：

```go
res, err := excelizex.EachMap(
    excelizex.Read[Row](wb.Sheet("导入")).Validate(myValidator),
    ctx,
    func(row Row) (Command, error) { return toCommand(row) },
    func(ctx excelizex.Context, cmd Command) error { return svc.Create(ctx, cmd) },
    excelizex.Concurrency(8),
)
```

`EachMap` 复用 `Each` 的完成、取消和 `FailFast` 语义；builder、`mapFn` 或回调为 nil 时在开始工作前返回错误。

### WriteErrors

`wb.WriteErrors(res)` 把目标 Sheet 的数据区重写为只保留失败行，并写入或更新错误列。错误列标题固定为 `错误原因`：

- `res` 为 nil 或没有行级错误时返回 nil，不修改 Sheet。
- `res.Complete()` 为 false 时返回错误，且在删除任何数据行前拒绝；`FailFast` 中止或 context 取消产生的部分结果不能回写。
- 已有 `错误原因` 列时按实际列索引更新，保留其右侧的数据；没有时追加到数据区末尾，多行/分组表头只写末级表头单元格。
- 提示行、已有合并单元格和上层表头文字保留；每个失败行的各条错误消息用 `"; "` 拼接写入。

## 字段 tag 参考

| 用途 | 写法 | 说明 |
| --- | --- | --- |
| 表头列 | `excel:"姓名"` | 绑定到该列名 |
| 忽略字段 | `excel:"-"` | 不参与读写 |
| 提示行 | `excel:"notice"` | 写出时从首行（或 Stream 首个产出）读取提示文案；读取核对用 `WithNotice` |
| 校验 tag | `validate:"required"` | Schema 只保存字符串，库不解析 |
| 嵌套展平 | `excel:",inline"` | 展平嵌套结构体；匿名嵌入保留完整字段路径，支持同名字段与遮蔽 |
| 动态列 | `excel:",extend"` | 字段为 `map[string]string` 或底层为 string 键值的命名 map 类型；也识别旧写法 `excel:"extend"` |
| 时间格式 | `time:"2006-01-02T15:04:05Z07:00"` | 读写 `time.Time` 的布局；写出默认 `2006-01-02` |

## 样式

`style` tag 用逗号分隔两个位置：第 1 段作用于表头行，第 2 段作用于数据区；同一段内用 `+` 组合多个样式名。例如 `style:"header-red,body"` 表示表头用 `header-red`、数据区用 `body`。提示行默认使用 `notice` 样式。

| 样式名 | 默认定义 |
| --- | --- |
| `notice` | 红色加粗、自动换行、锁定 |
| `header` / `header-red` | 加粗、锁定；`header-red` 为红色加粗 |
| `body` / `body-blue` | 文本格式、未锁定；`body-blue` 带浅蓝底色 |
| `locked` / `unlocked` | 只设置锁定 / 未锁定 |

自定义样式用 `style.New(name, &excelize.Style{...})` 创建后传给 `wb.RegisterStyle(s)`。

## 字段转换

单元格读到的值是 string，常见类型（string、数字、bool、time）由库自动转换。非零 `time.Time` 默认只写出日期 `2006-01-02`，零值写出空单元格；需要保留时分秒或时区偏移时用 `time` tag 指定布局：

```go
type EventRow struct {
    Date time.Time `excel:"日期"`
    At   time.Time `excel:"时间" time:"2006-01-02T15:04:05Z07:00"`
}
```

业务枚举或特殊格式写在 DTO 方法上。库导出两个兜底接口：

```go
type ExcelFieldImporter interface {
    ExcelField(header, raw string) (handled bool, err error)
}

type ExcelFieldExporter interface {
    ExcelExportField(header string) (val string, handled bool, err error)
}
```

实现兜底接口时由库直接断言接口并调用，不经过反射 `Call`：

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

也可以按字段名写方法，方法名由字段路径最后一段拼接：

```go
func (r *Row) ExcelGrade(raw string) error           { ... } // 读
func (r *Row) ExcelExportGrade() (string, error)     { ... } // 写
```

这类方法通过反射调用，比兜底接口慢一些，字段不多且不在意开销时更简洁。

转换优先级：

- 读：`Excel{字段}` → `ExcelField` → `time.Time`（按 `time` tag 或内置布局解析）→ 其他 `TextUnmarshaler` → 内置转换。
- 写：`ExcelExport{字段}` → `ExcelExportField` → `time.Time`（按 `time` tag，默认 `2006-01-02`）→ 其他 `TextMarshaler` → 内置转换。

想看两种写法的差距，可运行（5 个需转换字段的对照）：

```bash
go test ./bind/ -bench='BenchmarkBindRow_|BenchmarkExportRow_' -benchmem
```

一次性、只在业务中使用的转换逻辑也可以写在 `Each` 回调或 `Collect` 之后，不必挂到 DTO 上。

## 字段校验

库只提供 `Validator` 钩子，不内置也不解析校验 tag：

```go
type Validator interface {
    Validate(row any) error
}
```

`Validate(row any)` 在每行绑定完成后、`Collect` 收集结果或 `Each` 调用业务回调前执行，收到的始终是绑定结构体的指针 `*Row`；即使读取类型是 `Read[*Row]`，传入的也是 `*Row` 而不是 `**Row`。校验器对字段的修改会反映在 `Collect` 返回值和 `Each` 回调中。

```go
type rowValidator struct{ v *validator.Validate }

func (r rowValidator) Validate(row any) error {
    return r.v.Struct(row)
}

// Read[T](...).Validate(rowValidator{v: validator.New()}).Collect(ctx)
```

DTO 上的 `validate:"required"`、`validate:"len=18"` 等 tag 由项目使用的校验库解释，例如 go-playground/validator。

## 并发与资源

- `Workbook` 的库方法（`Save`、`Close`、`Apply`、读取、`WriteErrors` 等）内部用同一把互斥锁串行化，可以并发调用，包括与 `Each` 同时使用。
- `File()` 返回底层 `*excelize.File`，不受库锁保护，不要与正在并发执行的库方法同时使用同一句柄。
- `Stream` 的 `yield` 期间 `Apply` 持有锁；`Each` 回调在 `GetRows` 完成后执行，不持有该锁。
- `Each` / `EachMap` 默认并发为 1，`Concurrency(n)` 只限制同时执行的任务数，不会流式读取。
- `Open` 支持 `WithUnzipSizeLimit(n int64)` 和 `WithUnzipXMLSizeLimit(n int64)`。

## 依赖

模块要求 Go 1.22+。当前依赖 excelize `v2.9.0`，`go.mod` 还直接依赖 `go-playground/validator/v10`（测试和示例使用）与 `golang.org/x/sync`。

excelize 上游从 `v2.9.1` 起逐步提高 Go 版本要求：`v2.9.1` 要求 Go 1.23.0，`v2.10.0` 要求 Go 1.24.0，`v2.11.0` 要求 Go 1.25.0，`v2.11.1` 要求 Go 1.26.0。`v2.9.0` 受多条已公开安全公告影响，修复分布在 `v2.11.0` 和 `v2.11.1`。当前仓库没有升级依赖，也不声称这些风险已修复；升级需要同步调整 `go.mod`、CI 和文档中的最低 Go 版本。

## 示例

[`examples/enrollment`](examples/enrollment) 演示完整考务导入流程：模板下发、含错误交表、校验入库、错误列退回、修改后重导和名单导出：

```bash
go run ./examples/enrollment
```

[`examples/scores`](examples/scores) 演示分组表头、`excel:",extend"` 动态科目列、年级到班级的两级下拉和 `Stream` 汇总导出：

```bash
go run ./examples/scores
```

两个示例都支持 `-dir` 指定输出目录，默认写入各自目录下的 `out/`。生成文件说明见 [`examples/README.md`](examples/README.md)。Godoc 示例见 [`example_test.go`](example_test.go)，包含 `ExampleWrite_extend`、`ExampleWrite_stream`、`ExampleWrite_cascade` 和 `ExampleWrite_grouped`。

## 本地验证

在仓库根目录运行：

```bash
.agents/skills/verify-excelizex/verify all
```

该命令执行 `go vet ./...`、`go test ./...`、`go test -race ./...`，并核对各功能必跑用例、运行两个示例及检查生成的工作簿。需要 Bash、Go 1.22+；竞态检测需要 CGO 和 C 编译器。运行后会打印本次证据目录，日志、生成的工作簿和 `result.txt` 都保存在该目录。

只跑一项功能时，按[验证地图](.agents/skills/verify-excelizex/features/README.md)选择模式；例如 `.agents/skills/verify-excelizex/verify repair` 运行返修相关用例、报名示例和工作簿检查。`verify doctor` 检查 Go、模块、测试样本和 CGO 环境。

有界形式化验证：

```bash
.agents/skills/verify-excelizex-formal/check
```

该命令用 TLC 检查辅助表归属、扫描中止与错误回写、工作簿关闭三个有限状态模型（Companions、Scan、Lifetime），并用 Go API 核对结果。需要 Python 3.9+、Java 11+、Go 和 Git；默认使用 `GOTOOLCHAIN=go1.22.12`。首次运行会从 TLA+ v1.7.4 发布页下载 `tla2tools.jar` 到 `~/.cache/excelizex-formal` 并校验 SHA-256，离线时用 `TLA2TOOLS` 指向同版 jar。`--self-test` 会先注入 10 种故障并确认模型和 Go 用例都能检出。检查范围、边界和故障注入细节见[有界形式化验证](.agents/skills/verify-excelizex-formal/SKILL.md)。

## 旧版 API

旧版文档见 [README_v1.md](README_v1.md)（中文）和 [README_ENG_v1.md](README_ENG_v1.md)（English）。代码停在 git tag [`v1.5.7`](https://github.com/cyclonevox/excelizex/tree/v1.5.7)：

```bash
go get github.com/cyclonevox/excelizex@v1.5.7
```

旧版接口不再维护，也不提供兼容层。
