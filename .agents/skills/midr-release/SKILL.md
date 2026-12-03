---
name: midr-release
description: 准备 MIDR 的版本说明、版本号、静态 ZIP 和 GitHub Release 草稿验证。用于发版准备和发布产物复核。
---

# MIDR 发版

1. 核对目标提交与 PR 的用户可感知变化。在 [版本日志](../../../CHANGELOG.md) 中整理相应版本章节并同步 [VERSION](../../../VERSION)。
2. 执行 `bash scripts/check.sh`，再用 `bash scripts/package-release.sh` 带目标标签演练打包。核对 ZIP 内容和离线打开的效果。
3. 按 [发布手册](../../../docs/05-测试与发布/README.md) 核对发版提交、标签和 CI。只有当前任务授权发版时才推送标签或发布草稿。
4. 对最终产物记录版本号、提交、验证结果和上一可用版本，便于回滚。
