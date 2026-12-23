# 报名和返修

导入有错的报名表，退回失败行，修正后再导入。用户应能保留原始表头和有效数据。

## Sub-features

- `partial` 拒绝从中止的扫描结果生成破坏性回写。
- `column` 保留分组、原列顺序和错误快照，按行号回写。
- `roster` 验证从模板到录取名单的完整过程。

## How to get to it (user POV)

- 调用 `Read[T]` 的 `Collect`、`Each` 或包级 `EachMap`，检查顶层错误和 `Result`。
- 正常完成后以 `WriteErrors` 生成文件，修改后重导。完整示例在 `examples/enrollment`。

## Driving it with verify

**Preconditions**　`students_notice_partial_fail.xlsx` 和 `students_notice_fixed.xlsx` 在 `e2e/testdata/` 可读。

```bash
.agents/skills/verify-excelizex/verify repair
```

- **提前中止**　查看 `TestWriteErrorsRefusesIncompleteScan`。FailFast 或取消已产生部分错误时，回写应返回错误并保留原始行。
- **回写错误**　核对 `TestWriteErrorsGroupedPreservesHeadersAndMerges`、`TestWriteErrorsUpdatesExistingMiddleErrorColumn` 与 `TestErrorsDeepCopy`。上层标题和合并保持，原错误列就地更新，修改错误快照不影响结果。
- **核对名单**　查看 `repair-check.log` 和 `enrollment/` 下五份文件。返修表对应原第 5、6、8 行，逐行带原因。修改后三行都能在六人名单中找到。

## Gotchas

业务回调失败时顶层错误可能为空。先看 `err`，再看 `Complete()`、`HasErrors()` 和 `Errors()`。并发录取顺序可能变化，名单按成员核对。
