---
version: V1
feature_id: V1-FR-004
domain: 平台
spec_status: Ready
risk: 高风险
---
# Provider 与适配器

## 功能卡

| 项目 | 内容 |
| --- | --- |
| 上游依赖 | V1-FR-003 |

## 目标与范围

所有者在 `/admin/models` 配置文本渠道和模型，先试跑再启用。首版走通内置 Mock 以及可配置的 OpenAI Chat Completions 兼容协议。真实上游验收需要部署方指定端点、模型和凭据。依赖 [成员管理](03-成员管理与审计.md) 与 [D002](../../../06-决策记录/V1-冻结决策.md#d002-文本适配器)。

## 需求说明

- 渠道绑定适配器、部署允许的端点别名和凭据引用。模型使用组织内唯一别名，绑定渠道与上游模型标识。模型修订固定渠道配置版本，测试成功才可发布。渠道停用阻止新调用。已有运行按接单时的快照推进到终态。
- 管理员查看配置摘要和试跑结果。所有者创建修订、运行试跑、启停和回退到通过试跑的修订。编辑表单保留输入，失败显示稳定错误与请求 ID。凭据值由部署提供，后台对其显示配置状态。
- 网关规范化单轮或多轮文本输入、文本输出和错误，区分超时、上游限流、拒绝和响应解析失败。
- 文本扩展按 [D004](../../../06-决策记录/V1-冻结决策.md#d004-文本协议扩展)增加 Anthropic Messages 和 OpenAI Responses。所有者为各协议建立渠道修订、试跑及启用模型。原有 Chat Completions 和 Mock 修订可继续调用或作为回切目标。

## 接口契约

配置与调用见 [共享契约](../../../04-技术架构/V1-平台接口与数据.md#模型与渠道)。

## 数据与事务

模型修订与渠道修订采用不可变快照。试跑记录固定模型修订。启用事务检查试跑证据、当前渠道状态及别名版本，原子写入生效指针和审计。

## 验收标准

#### AC01 注册与最小调用契约
Given 内置 Mock 和以本地假上游运行的兼容适配器。\
When 两者提交同一文本请求。\
Then 输出相同结构的成功结果，厂商细节留在适配器内。

#### AC02 试跑与修订回退
Given 同一别名的已验证修订和未验证修订。\
When 尝试启用未验证版本，再验证、启用并回退。\
Then 首次启用被拒绝，回退恢复已验证配置，既有运行的修订快照保持不变。

#### AC03 凭据、网络权限与错误
Given 受限后台角色、未批准端点、缺失凭据和上游超时夹具。\
When 修改配置、试跑或查看诊断。\
Then 未授权操作及目的地被拒绝，可观察到脱敏且稳定的错误，响应和日志无凭据值。

#### AC04 文本协议扩展与错误归一化
Given 两个扩展协议的本地假上游、含系统指令的多轮文本，以及正常、截断、拒绝和故障响应。\
When 通过固定协议修订请求网关。\
Then 各协议收到正确鉴权、角色顺序和 Token 上限，只有可用文本进入归一化结果。限流、超时、拒绝及无效响应返回稳定且脱敏的错误。

#### AC05 新协议试跑、小灵调用与回切
Given 同一别名拥有旧协议修订和两个扩展协议修订。\
When 逐一通过试跑并启用，从小灵发起运行，随后回切旧协议。\
Then 运行文本来自对应上游，已有运行和幂等重试保留原修订，新运行使用回切后的修订。

#### AC 逐项测试设计

| AC | 测试层级 | 目标资产 | 目标命令 | 证据状态 |
| --- | --- | --- | --- | --- |
| AC01 | 契约 | `backend/internal/integrations/llm/adapter_test.go` | `cd backend && go test ./internal/integrations/llm -run TestTextAdapterContract` | 本地通过 |
| AC02 | 集成 | `backend/internal/api/models_test.go` | `cd backend && go test ./internal/api -run TestModelRevision` | 本地通过 |
| AC03 | 集成 | `backend/internal/api/models_test.go` | `cd backend && go test ./internal/api -run TestProviderFailureBoundary` | 本地通过 |
| AC04 | 契约 | `backend/internal/integrations/llm/protocols_test.go` | `cd backend && go test ./internal/integrations/llm -run TestTextProtocol` | 本地通过 |
| AC05 | 跨服务与浏览器 | `scripts/check-stack.sh`、模型渠道和小灵 | `bash scripts/check-stack.sh` 并走查产品界面 | 本地通过 |

## 技术设计

[Provider 与适配器技术设计](04-Provider与适配器-技术设计.md)。

原型中的 23 个参考适配器按[内置适配器迁移清单](../../../plan/内置适配器迁移清单.md)登记。小灵使用模型修订 ID 锁定运行配置，行为见[跨服务执行契约](../../../04-技术架构/V1-小灵跨服务执行契约.md#接单与配置快照)。

## 实现与验证

- 2026-12-04 使用 Mock、本地假上游及隔离 PostgreSQL 16 执行命令表中的契约和集成测试。验证修订发布与回退、管理员查看与写入隔离、端点拒绝、缺失凭据、超时及脱敏错误响应。
- 浏览器在「模型渠道」实际创建 Mock 渠道及模型，完成试跑与启用。Compose 冒烟验证修订变更后小灵既有运行的快照保持，新运行选用新修订。真实兼容上游在受控部署中验收。
- Anthropic Messages 与 OpenAI Responses 的契约、产品走查和跨协议回切见[文本协议扩展验收记录](../../../05-测试与发布/V1-平台开发与验收门禁.md#文本协议扩展验收记录)。
