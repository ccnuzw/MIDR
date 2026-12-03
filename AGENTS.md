# MIDR 开发说明

MIDR 当前处于产品探索阶段，玉米价格情景推演是已有的静态页面样例。项目入口见 [README.md](README.md)，产品、规格和原型索引见 [文档中心](docs/README.md)。进入子目录后，继续遵循该目录的 `AGENTS.md`。

工程代码、测试、数据和运行证据遵循 [工程规范](docs/01-项目概览/工程规范.md)。

新增程序按约定的模块与分层落位，跨服务变更执行 `bash scripts/check-stack.sh`。[应用架构与开发](docs/01-项目概览/应用架构与开发.md)

修改应用时读取相应模块规则。[Web](web/AGENTS.md) · [Go API](backend/AGENTS.md) · [Agent](agent/AGENTS.md) · [CLI](cli/AGENTS.md)

## 开发顺序

1. 先看 `git status --short`，核对现有实现、文档和用户改动，限定本次变更范围。
2. 按 [项目推进流程](docs/01-项目概览/项目推进流程.md) 选择当前任务的起点。点子可直接做小原型验证。需要评审的方案走 `design`，并在 `docs/design` 交付 Markdown 方案和 HTML 演示。纳入产品范围的行为关联规格与可复现的验收条件，多阶段变更使用 [实施计划](docs/plan/README.md)。
3. 对可自动化的行为，先让定向测试复现问题，再实现并重跑。界面改动按规格走查关键流程，记录实际运行环境和证据。
4. 执行 `bash scripts/check.sh`。代码、规格、原型、测试和发布证据按 [贡献指南](CONTRIBUTING.md) 保持同步。

## 项目技能

| 场景 | 入口 |
| --- | --- |
| 研究、访谈与设计双交付 | [design](.agents/skills/design/SKILL.md) |
| 提交前检查、定位 CI 失败 | [ci-check](.agents/skills/ci-check/SKILL.md) |
| 分析跨模块设计、技术选型和迁移 | [architecture-engineer](.agents/skills/architecture-engineer/SKILL.md) |
| 制作或评审交互原型 | [prototype](.agents/skills/prototype/SKILL.md) |
| 设计或实现界面 | [ui-design](.agents/skills/ui-design/SKILL.md) |
| 准备版本与验收发布产物 | [midr-release](.agents/skills/midr-release/SKILL.md) |

界面动效、移动浏览器、品牌、幻灯片和助手运行复盘的入口见 [双端技能清单](docs/01-项目概览/参考仓库对照.md#技能与配套资产)。

Git 预提交钩子检查暂存快照。保留用户现有改动，修复实际失败原因，按项目约定维护测试与当前文档。内部经营数据、凭据和本机环境配置按资料授权范围使用。
