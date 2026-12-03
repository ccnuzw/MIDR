---
name: slides
description: 设计并制作 MIDR 的离线 HTML 演示文稿、决策汇报或数据故事，规划叙事顺序、图表和逐页版式。
---

# 演示文稿

1. 确定受众、时长、决策和可公开数据。把每张幻灯片的标题写成可由该页证据支持的结论。
2. 按需读 [叙事策略](references/slide-strategies.md)、[版式](references/layout-patterns.md)、[文案](references/copywriting-formulas.md)。在仓库根目录运行 `python3 .agents/skills/slides/scripts/search-slides.py "metrics dashboard" -d layout` 查询参考，也可用 `-d strategy`、`-d copy` 或 `-d chart`。
3. 用 [HTML 模板](deck.example.html) 建立离线版本。按 `design-system` 选样式，图表给出来源、时点、单位、图例与可读的文字结论或数据表。
4. 用真实投影宽度、窗口缩小、键盘和打印预览检查有效视区、内容裁切、对比度和页序。
