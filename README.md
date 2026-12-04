# MIDR

MIDR 目前处于产品探索阶段。公开仓库提供可运行的应用骨架及设计模板。点子、原型、立项和交付按 [项目推进流程](docs/01-项目概览/项目推进流程.md) 衔接，项目资料入口见 [文档中心](docs/README.md)。

## 启动应用骨架

启动 Docker 后，在仓库根目录执行以下命令。已有 `.env` 时保留它并按 `.env.example` 补齐本地值。启用小灵前，在 `.env` 中为 `MIDR_GO_TO_AGENT_TOKEN` 和 `MIDR_AGENT_TO_GO_TOKEN` 分别配置独立的随机值，各至少 32 字符，例如分别执行两次 `openssl rand -hex 32`。两项留空时仍可使用账户与模型配置，小灵的运行接口不可用。

```sh
cp -n .env.example .env
docker compose up --build --wait
```

浏览器打开 `http://127.0.0.1:8088` 登录，访问 `/status` 可查看 PostgreSQL、Redis 和 Agent 的状态。用 `docker compose down` 停止服务并保留数据卷。技术栈、单模块开发和测试见 [应用架构与开发](docs/01-项目概览/应用架构与开发.md)。

首次开通组织时运行 `docker compose exec backend midr-bootstrap`，按提示填写组织名称、所有者邮箱和密码。密码输入不回显。重复开通返回冲突（退出码 `2`）。API 在启动时应用版本化 PostgreSQL 迁移。

通过 TLS 反向代理部署时，将 `MIDR_PUBLIC_ORIGIN` 设置为浏览器使用的 HTTPS 来源，含非默认端口且末尾无斜杠。此模式下使用 `Secure` 会话 Cookie。环回地址支持 HTTP 本地调试。

首次验证时，用所有者账户在「模型渠道」创建并启用 Mock 渠道，新增文本模型，试跑通过后启用该修订，再从「小灵会话」选择该模型运行。公开 CI 用 `bash scripts/check-stack.sh` 在独立 Compose 项目中复现这条流程。

接入文本上游时，通过 `MIDR_PROVIDER_ENDPOINTS` 将别名映射到完整请求 URL，通过 `MIDR_PROVIDER_CREDENTIALS` 将别名映射到凭据。两项均接收 JSON 对象。后台创建渠道时选择 OpenAI Chat Completions、Anthropic Messages 或 OpenAI Responses，再填写对应的端点引用和凭据引用。各协议的端点路径和迁移回切步骤见 [V1 平台上线与回退](docs/05-测试与发布/V1-平台上线与回退.md)。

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
