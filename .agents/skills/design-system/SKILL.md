---
name: design-system
description: 设计和维护 MIDR 的基础、语义和组件令牌，以及组件状态、规格、主题与 CSS 变量。
---

# 设计系统

1. 从现有页面盘点重复值和应用位置，确认颜色、间距、字体、焦点、图表系列和状态。按 [令牌架构](references/token-architecture.md) 建立基础值 → [语义角色](references/semantic-tokens.md) → [组件角色](references/component-tokens.md)。按需参考 [基础令牌目录](references/primitive-tokens.md)。
2. 在设计文档记录 [组件规格](references/component-specs.md) 和 [状态与变体](references/states-and-variants.md)。验证键盘、禁用、错误、窄屏与两套数据系列同时显示时的辨识度。
3. 用 [JSON 模板](tokens.example.json) 维护候选令牌。在仓库根目录运行 `node .agents/skills/design-system/scripts/tokens.mjs .agents/skills/design-system/tokens.example.json` 校验引用并在标准输出生成 CSS。将使用的 CSS 与已评审的规格一并更新。

模板中的数值仅供起步。实际项目值由设计评审确认，产出使用原生 CSS 自定义属性。
