---
name: ci-check
description: 运行 MIDR 的提交前检查、复现 GitHub Actions 失败并核对验收证据。用于代码或文档变更交付、检查失败排查和 PR 评审。
---

# MIDR 提交前检查

1. 查看 `git status --short` 并核对影响范围。用 `bash scripts/check.sh --changed` 自动选择，或指定 `docs`、`prototype`、`workflow`。
2. 对行为变更执行相关功能规格的测试步骤，核对预期结果与实际结果。文档变更用已安装的 `spec-docs-pro` 追加编号与状态检查。
3. 运行 `bash scripts/check.sh --all`。CI 用同一入口，Node.js 版本见 `.node-version`。若缺少 `actionlint`，按 [项目说明](../../../README.md) 安装。需要补齐文件末尾换行时，在确认工作区改动后用 `--fix`。
4. 遇到 CI 失败时记录失败步骤、当前提交、工具版本和首个报错，复现后修复原因，再跑定向检查与全量检查。
5. 预提交失败时检查暂存内容，例如运行 `git diff --cached --stat`。修复后重新暂存本次改动。报告执行过的命令及结果，标出尚待业务或浏览器验证的场景。

检查定义与发布门禁见 [测试与发布](../../../docs/05-测试与发布/README.md)。
