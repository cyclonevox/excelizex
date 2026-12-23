---
name: verify-excelizex-formal
description: "对 Excelizex 的辅助表归属、扫描完成与错误回写、工作簿互斥和关闭执行 TLA+ 有界模型检查及真实 Go API 对照。修改 Apply、Collect、Each、EachMap、WriteErrors、Save、Close 或检查取消时序时使用。"
---

# Excelizex 有界形式化验证

## 运行

在模块根目录执行以下命令。第一条用于日常验证。第二条先注入十种故障，每种都必须被 TLC 和相应 Go 用例发现，随后对原工作区重新执行第一条的全部检查。

```bash
.agents/skills/verify-excelizex-formal/check
.agents/skills/verify-excelizex-formal/check --self-test
```

需要 Git、Python 3.9+、Java 11+ 和 Go。默认使用 `GOTOOLCHAIN=go1.22.12`，已显式设置时沿用环境值。`JAVA` 可指定 java 可执行文件。首次运行会从 [TLA+ v1.7.4](https://github.com/tlaplus/tlaplus/releases/tag/v1.7.4) 下载 `tla2tools.jar` 到用户缓存并校验 SHA-256。离线时用 `TLA2TOOLS` 指向同版 jar，提前准备 Go 模块和工具链。检查使用独立的临时目录和 Go overlay。不会写入产品源码、依赖或测试样本。

读取终端 `Evidence` 指向的目录。可通过 `EXCELIZEX_EVIDENCE_DIR` 指定证据父目录。确认退出码为 0、`result.txt` 为 PASS、三份 TLC 日志队列清空、`api.go.log` 中 613 个子用例和 `locks.go.log` 中两条探针用例全部通过。自检时按规则命名的失败日志是预期反例。编译失败、用例缺失、非预期异常均不能算作检出。

用 pstack 的 `/statechart` 技能解读每个 TLA+ 结果。保留最短反例、未检查的规则和图中省略的步骤。区分故障注入与正常运行。报告每个模型的不同状态数、边界、真实用例和未验证部分。如果当前代码出现反例，按步骤回放首个分歧，区分模型遗漏和真实缺陷。保留原始证据，单独报告真实缺陷，避免通过放宽不变量消除失败。

## 模型怎样对应代码

| 模型 | 代码覆盖 | 要保护的行为 |
| --- | --- | --- |
| [Companions](Companions.tla) | `write.go` 的 Apply、buildPlan、resolveValidationPlan、resetForApply、reconcileCompanion，`ownership.go` 的 planCompanion、sheetCodeName | 用户表必须保留。需要占用时先拒绝，避免清空原表。成功时只保留需要的自有辅助表。 |
| [Scan](Scan.tla) | `read.go` 的 Collect、Each、EachMap、SetFailFast、SetConcurrency，`options.go` 的 applyReadOptions、resolveConcurrency，`result.go` 的 addError、markComplete、Complete、WriteErrors、removeDataRows | 仅正常扫描可标记完成。无行错误时保持原表，有行错误且扫描中止时拒绝回写，避免丢失未检查行。 |
| [Lifetime](Lifetime.tla) | `workbook.go` 的 getRowsLocked、Save、Close，`write.go` 的 Apply，`result.go` 中实际改表的 WriteErrors，`sheet.go` 的 Sheet、Read、Write | 同一时刻只有一个调用可使用文件。关闭后清空句柄，后续调用不得访问已关闭的文件。 |

每份模型的同名 `.cfg` 指定检查规则。TLC 单工作线程遍历可达状态并检查死锁。终态允许原地结束。[真实 API 对照](boundaries_test.go)检查可观察结果，[运行脚本](check)中的 FAULTS 记录每条规则的两个故障版本和预期失败。

- **辅助表**。一次持锁 Apply，两个候选表名与目标表互异。每张辅助表取不存在、归本表、无标记、归其他目标、类型不符五种状态，组合四种需求，共 100 组。只需要级联表的情况用当前实现接受的双向级联构造，仅检验归属。外部复制或伪造完全相同的标记、定义名称、Excel 公式和 I/O 失败后的回滚不在范围内。
- **扫描**。从表头校验通过开始，0 至 3 个非空行，Collect 顺序执行，Each 并发上限取 1 或 2，FailFast 分别开关。EachMap 复用 Each。区分记录行错、工作任务返回、等待结束和检查父上下文。已开始的任务可继续完成。取消按可观察的信号建模，截止最后一次父上下文检查。回写使用同一份没有外部改动的表。Go 用例覆盖 150 组输入和 3 个取消场景。
- **关闭**。一个打开的工作簿，取行、保存、重建、错误回写各一次，关闭两次。每次调用拆分为取锁、检查、使用、必要时清空句柄、解锁。Go 运行两次关闭不可区分时的 360 种串行顺序。探针在串行调用中用 TryLock 检查五处句柄判断是否已持锁。文件操作视为能返回，排除 File 逃逸、回调重入、panic、锁饥饿和永不返回的 I/O。
- **结论**。有界状态空间的检查不能证明任意行数、任意 goroutine 调度或 Go 实现与模型完全等价。依赖风险、实际文件内容、竞态与其他功能仍需独立验证。完整回归见 [verify-excelizex](../verify-excelizex/SKILL.md)。

## 同步记录

2026-12-23 核对时的基线提交为 `eac2147dfdf74ceb7077df1da94592acf9b6850a`。受检修复包含在提交 `6ad5fa71fcd3ecd01e802a5b7628e25b1779dcb6` 中。实际核对版本以 [verified.sha256](verified.sha256) 中的源码、模块、模型、配置和验证程序指纹为准。仅检出基线提交无法复现本次结果。

指纹变化时脚本会报告需要核对的文件，并拒绝把旧验证结论沿用到新版本。用 `/maintain-formal-verification-skill` 核对基线以来的提交、工作区差异及新增的文件访问路径。逐项检查原子步骤、分支、取消和锁的边界。按真实契约修订模型、配置、用例与故障注入点。确认对应关系后，按清单逐行复算变更文件的 SHA-256，复跑自检和常规验证。仅当已核对的版本进入提交且验证通过后才将同步提交更新为对应的完整提交号。
