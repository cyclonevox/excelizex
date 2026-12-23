# 并发、取消与资源释放

业务回调应按设置的并发度运行，取消能反馈给调用方，文件关闭后的操作能明确失败。

## Sub-features

- `workers` 核对串行默认值、并发上限和批量导入。
- `cancel` 核对首行前、处理中和最后一次回调中的取消。
- `close` 核对并发保存、关闭与再次关闭。

## How to get to it (user POV)

- 使用 `Read[T]` 的 `SetConcurrency`、`Each`、`Collect` 和包级 `EachMap`，传入可取消的 context。
- 通过 `Open` 读入文件，执行 `Save` 和 `Close`，调用方另行关闭输入文件。

## Driving it with verify

**Preconditions**　支持 Go 竞态检测，`go env CGO_ENABLED` 输出 1，C 编译器可用。

```bash
.agents/skills/verify-excelizex/verify concurrency
```

- **导入与保存**　`TestConcurrentBatchImport` 使用 8 个工作协程处理 120 行，每个名字只出现一次。`TestConcurrentEachAndSave` 应通过竞态检测。
- **取消与参数**　`TestEachContextSemantics` 核对末行取消、空表和失败优先级。`TestEachMapNilArguments` 要求参数错误正常返回。
- **回收资源**　`TestResourceDisciplineOpenPath` 和 `TestClosedWorkbookOperations` 核对重复关闭与已关闭工作簿的操作。

## Gotchas

并发度只限制执行中的任务数。整表和任务列表会占用内存。竞态检测只覆盖实际执行路径。涉及中断后的回写时再运行 [repair](repair.md)。
