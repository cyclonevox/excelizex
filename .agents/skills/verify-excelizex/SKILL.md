---
name: verify-excelizex
description: "验证 Excelizex 的 Go API 和实际 XLSX 文件。修改导入导出、字段转换、回写、级联、并发或资源释放后，按功能复验或运行发布前回归。"
---

# Excelizex 验证

## Launch

从模块根目录使用 Bash 和 Go 1.22 以上版本。库和两个示例均为短时进程，无需端口、数据库或账号。首次运行需要能下载模块或已有缓存。先执行环境检查，再运行选定的流程。需要复现 CI 的 Go 版本时，在命令前加 `GOTOOLCHAIN=go1.22.12`。

## Doctor

运行 `.agents/skills/verify-excelizex/verify doctor`。确认输出包含当前模块路径、预期 Go 版本与 `Doctor OK`。该命令只核对模块和关键样本，并报告 CGO 配置。全量及并发检查还需要支持竞态检测的 Go 平台、CGO 和 C 编译器。遇到意外失败先重跑 doctor，保留首次失败日志。

## Drive

读取[功能地图](features/README.md)，根据改动选择所有相关入口。执行对应文档中的命令。跨功能改动或完整验收使用以下命令。

```bash
.agents/skills/verify-excelizex/verify all
```

全量运行 vet、普通与竞态测试、两个示例和多表场景。脚本使用当前模块文件，禁用外部 Go 工作区和测试结果缓存。若发生错误，按日志中首个失败步骤定位，修正后重跑该组和原验收命令。用例缺失、跳过或前置条件不满足时报告未完成的入口。

改动辅助表归属、扫描完成与错误回写、工作簿加锁或关闭时，另行运行 [verify-excelizex-formal](../verify-excelizex-formal/SKILL.md)。该项有界验证有独立入口和运行环境。

## Evidence

读取终端 `Evidence` 指向的独立目录。成功需要退出码 0、`result.txt` 记录对应的 PASS，以及所选功能要求的文件和断言日志。每个步骤的日志包含命令、输出和退出码。报告功能、实际命令、观察到的值、证据路径和未覆盖项。仅全量模式通过后报告全套通过。

运行前可设置 `EXCELIZEX_EVIDENCE_DIR` 指定证据父目录。默认使用系统临时目录，长期保留时选用仓库外的持久目录。示例包含合成身份信息。不要把用户文件作为夹具，也不要将运行产物提交到仓库。

## Cleanup

每次使用新目录，可并行运行。Go 进程退出时回收测试临时目录，示例通过 `-dir` 写入本次证据目录。保留证据，检查 `result.txt`、日志及工作簿在进程退出后仍能打开。核对 `git status --short`，确认没有改动原有工作和 `e2e/testdata`。不必重新生成样本。

## Helpers

- [verify](verify) 是唯一命令入口，运行 `.agents/skills/verify-excelizex/verify --help` 查看选项。测试改名时同步更新其中的 `cases_for` 和对应功能页。
- [workbooks_test.go](workbooks_test.go) 由脚本显式运行。它重开本次生成的文件并校验单元格、合并区域与验证规则。单独运行 `go test ./...` 会跳过隐藏的技能目录。这里验证文件结构，桌面 Excel 的交互效果需另行核对。
