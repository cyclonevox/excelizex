# 模板、读写往返与成绩汇总

业务方下发模板，导入填好的工作簿，再把包含动态科目的成绩流式导出。

## Sub-features

- `template` 核对提示、下拉、样式、保护与空模板。
- `columns` 核对动态表头、分组、样式组合和 builder 追加语义。
- `stream` 核对首行提示、大批量回读及汇总文件。

## How to get to it (user POV)

- 用 `Write[T]` 配合 `Template`、`Rows` 或 `Stream`，通过 `Apply` 和 `Save` 生成文件。
- 使用 `Open` 后以 `Read[T].Collect` 回读。成绩示例在 `examples/scores`。

## Driving it with verify

**Preconditions**　环境检查通过，示例可在独立目录生成合成成绩。

```bash
.agents/skills/verify-excelizex/verify roundtrip
```

- **分发模板**　`TestTemplateDistributeFillRead` 验证解保护后填入的两行均读回。样式缓存键和重新注册用例必须通过。
- **生成动态列**　`TestExtendHeaderValidationBeforeMutation` 要求无效表头被拒绝且原表保留。核对显式和推断列均能往返。
- **流式汇总**　`TestStreamExportThenReimport` 回读 500 行。查看 `roundtrip-check.log`，应重开 `scores/` 中三份文件，汇总含两行三科成绩，合并区域为 A2:C2 和 D2:F2，班级列含 INDIRECT 验证。

## Gotchas

空流仍需表头。显式提示优先。复用同一 builder 会追加行，验证替换整批数据时需新建 builder。
