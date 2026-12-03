# MIDR

MIDR 目前处于产品探索阶段。公开仓库提供可运行的应用骨架及设计模板。点子、原型、立项和交付按 [项目推进流程](docs/01-项目概览/项目推进流程.md) 衔接，项目资料入口见 [文档中心](docs/README.md)。

## 启动应用骨架

启动 Docker 后，在仓库根目录执行以下命令。已有 `.env` 时保留它并按 `.env.example` 补齐本地值。

```sh
cp -n .env.example .env
docker compose up --build --wait
```

浏览器打开 `http://127.0.0.1:8088`，页面会显示 PostgreSQL、Redis 和 Agent 的状态。用 `docker compose down` 停止服务并保留数据卷。技术栈、单模块开发和测试见 [应用架构与开发](docs/01-项目概览/应用架构与开发.md)。

## 本地开发

准备 Git、Bash、Node.js 22 和 `actionlint`。打包另需 `zip`。使用 Homebrew 可运行 `brew install actionlint`。也可以用 Go 将 CI 使用的版本安装在项目内。

```sh
GOBIN="$PWD/.tools" go install github.com/rhysd/actionlint/cmd/actionlint@v1.7.7
```

```sh
bash scripts/check.sh
bash scripts/install-hooks.sh
```

本地检查和 CI 使用同一入口。规格、验收、版本发布和回滚流程见 [贡献指南](CONTRIBUTING.md) 与 [测试和发布](docs/05-测试与发布/README.md)。

改动期间可使用 `bash scripts/check.sh --changed` 选择受影响的检查组，交付前执行全量检查。工程流程的来源和适配情况见 [参考仓库对照](docs/01-项目概览/参考仓库对照.md)。

Codex 和 Claude Code 的项目钩子配置、触发范围和启用方式见 [助手钩子](docs/05-测试与发布/助手钩子.md)。
