---
name: ui-styling
description: 实现 MIDR 网页的 Tailwind 或原生 CSS 样式、响应式布局、主题变量与可访问控件。适用于表单、弹窗、表格、筛选条件和图表容器的具体实现。
---

# 界面样式实现

1. 从现有页面和已定稿原型读取实际布局与样式。应用页面沿用 `web/` 的 Tailwind 和 shadcn/ui 组件约定，独立原型使用原生 CSS。按 `design-system` 维护令牌。
2. 优先使用原生的 `button`、`details`、`dialog`、`label` 和 `table`。先验证键盘、关闭后的焦点、错误反馈、标签可读性，再调整样式。
3. 使用 Grid 或 Flex 完成布局，窄屏观察图表、长字段和表格的溢出边界。处理 `:focus-visible`、禁用、加载、空值、错误及 `prefers-reduced-motion`。
4. 执行实际尺寸与极值走查。已有 React、Tailwind 或 Radix 模块可沿用其已采用的工具链。引入新依赖时同时比较现有浏览器能力与维护成本，参照 `pick-ui-library`。
