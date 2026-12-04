# 测试与发布

## 检查

`bash scripts/check.sh` 或 `bash scripts/check.sh --all` 运行全量检查。`--changed` 根据主线分叉点和工作区选择检查组，也可以直接传入 `docs`、`prototype`、`workflow`。添加 `--fix` 可补齐文本文件末尾换行。

全量检查覆盖基础文件规范、JSON、仓库相对链接、运行入口和设计演示的内联 JavaScript、工程脚本及 GitHub Actions。Git 钩子从暂存内容执行全量检查。Claude Code 和 Codex 的编辑反馈见 [助手钩子](助手钩子.md)。浏览器交互与模型行为按对应规格验收。

安装了 `spec-docs-pro` 时，可以用该技能的 `check-docs.mjs --docs docs` 追加编号、状态和验收追踪检查。

## 发布

V1 平台使用[开发与验收门禁](V1-平台开发与验收门禁.md)和[上线与回退](V1-平台上线与回退.md)交接应用部署。

当前静态 ZIP 脚本供有原始原型的本地工作区使用。公开仓库首次推送静态发布标签前，需将打包入口切换到可公开的原型。

1. 更新 `VERSION`，在 `CHANGELOG.md` 写入同版本的 `## [MAJOR.MINOR.PATCH]` 章节。合并后确认 `Quality gate` 通过。
2. 可先运行 `bash scripts/package-release.sh v0.1.0 dist` 演练。在 `dist` 中运行 `shasum -a 256 -c MIDR-v0.1.0.zip.sha256` 或 `sha256sum -c MIDR-v0.1.0.zip.sha256`。解压后离线打开 `index.html`，验证「模型说明」与基准推演，并复核发布日志。
3. 将该提交的 `vMAJOR.MINOR.PATCH` 标签推到 GitHub。工作流先核对标签、`VERSION` 和发布日志，再复用全量检查并生成 GitHub Release 草稿。重跑会更新草稿中的 ZIP 和校验文件。维护者验收后可发布，已发布版本的修订使用新标签。
4. 出现回归时，从上一通过验收的发布下载 ZIP 恢复；修复后用新的版本号重新发版。保留历史标签以便追查。

静态 ZIP 用于独立原型。应用容器通过 [Compose](../../compose.yml) 验证。GitHub Actions 的 [镜像发布](../../.github/workflows/publish-images.yml) 先执行 CI，再发布 `linux/amd64` 镜像 `ghcr.io/ccnuzw/midr-platform-web`、`ghcr.io/ccnuzw/midr-platform-backend` 和 `ghcr.io/ccnuzw/midr-platform-agent`。镜像标签使用完整提交 SHA，部署时记录同批镜像的摘要。实际托管环境配置在部署时确定。
