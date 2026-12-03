# 候选方案切换器

在评审页底部放置同一组切换控件。候选区域共享输入、度量、文案和测试数据，切换器保持可见。以短名称区分候选方案，评审后在方案文档记录选中的名称、理由与落地约束。

```html
<div class="prototype-picker" role="group" aria-label="候选方案">
  <button type="button" data-panel="compact" aria-pressed="true" aria-controls="compact">紧凑</button>
  <button type="button" data-panel="expanded" aria-pressed="false" aria-controls="expanded">展开</button>
</div>
<section id="compact" data-variant aria-label="紧凑方案"></section>
<section id="expanded" data-variant aria-label="展开方案" hidden></section>
```

```css
.prototype-picker {
  position: sticky;
  inset-block-end: 0.75rem;
  z-index: 1;
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 0.25rem;
  padding: 0.375rem;
  background: #15181c;
  border-radius: 1.25rem;
}
.prototype-picker button {
  min-block-size: 2.75rem;
  padding-inline: 0.75rem;
  color: #fff;
  background: transparent;
  border: 1px solid transparent;
  border-radius: 1rem;
}
.prototype-picker button[aria-pressed="true"] { background: #424a55; }
.prototype-picker button:focus-visible { outline: 2px solid #a2c8ff; }
```

将控件放到原型可滚动区域尾部，与候选方案内容共享一个滚动容器。若需从页面任意位置切换，可改用固定定位并为底部留出安全区和控件占位。

```js
const picker = document.querySelector('.prototype-picker');
const buttons = [...picker.querySelectorAll('[data-panel]')];
const panels = [...document.querySelectorAll('[data-variant]')];

for (const button of buttons) {
  button.addEventListener('click', () => {
    for (const candidate of buttons) candidate.setAttribute('aria-pressed', String(candidate === button));
    for (const panel of panels) panel.hidden = panel.id !== button.dataset.panel;
  });
}
```

将状态放入共享模型，并在切换后渲染当前候选方案。有动效时可增加独立的重播按钮，重播沿用当前输入并遵循减少动态效果的偏好。验收键盘切换、窄屏按钮换行、隐藏区域的焦点和用户选择的保留。
