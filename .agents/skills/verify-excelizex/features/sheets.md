# 辅助表归属与级联下拉

重复生成模板时，库应只清理自己拥有的对象。不同表、不同下拉组可以使用相同的父选项。

## Sub-features

- `ownership` 区分用户表和库创建的辅助表，覆盖长表名截断冲突。
- `cascade` 验证多级下拉、不同组的同名选项和定义名称作用域。
- `rebuild` 验证多表文件重开、清理及重建时的隔离。

## How to get to it (user POV)

- 在已有文件上执行 `Write[T]`，组合 `Dropdown`、`Cascade` 和 `Template`。
- 在不同工作表上分别用 `Rows`、`Stream` 写入，保存重开后重新应用配置。

## Driving it with verify

**Preconditions**　使用本次生成的工作簿。用例自行创建用户同名表及定义名称。

```bash
.agents/skills/verify-excelizex/verify sheets
```

- **检查冲突**　`TestApplyPreservesUnownedCompanionSheets` 和 `TestCascadePreflightDoesNotMutate` 确认无关用户表保持原值，配置冲突时拒绝改表。
- **检查级联**　`TestCascadeOneValidationPerColumn` 要求每列恰有一条校验，只有根列使用普通列表。检查同批大小写冲突被拒绝、跨表局部名称可共存。
- **核对三个阶段**　对照 `sheets-check.log`、`before.xlsx`、`cleared.xlsx`、`rebuilt.xlsx`。清理甲表后甲的辅助表消失。三个阶段中乙表仍保留杭州、级联公式和局部名称，`备份_tree!A1` 仍是“用户内容”。

## Gotchas

仅同名或隐藏不足以确认归属。检查名称时要同时核对作用域、公式和实际数据。文件可重开也可能缺少下拉规则。
