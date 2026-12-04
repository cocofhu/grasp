# 主 Web 的界面样式

| 用途 | 定义与用法 |
| --- | --- |
| 字号、行高、圆角 | `designTokens.json` 是 Tailwind、组件 CSS、ECharts、Monaco 和终端共用的数值表。正文小字用 `text-body-sm`，控件用 `text-control`，说明用 `text-caption`。独立的细分字号可用 `text-size-12-5`。这些字号只设置 font-size，行高按页面需要单独指定。 |
| 组件 CSS | 引用 `var(--font-size-control)`、`var(--line-height-px-18)`、`var(--radius-control)` 等变量。常规控件、卡片和外壳分别使用 `rounded-md`、`rounded-lg`、`rounded-xl`。 |
| 颜色和阴影 | 明暗表面的颜色在 `designTokens.json`，主题状态色在 `global.css`。控件的阴影、渐变、侧栏、弹层、附件和预览的专用配色在 `palettes.css`。需要具体数值的终端、SVG 和图表使用数值表或对应的图表配色模块。 |
| 交互控件 | 按钮、选择器、弹窗和行操作菜单优先使用 `components/ui/` 中的组件。原生按钮可以用 `btn-accent` 共用主操作的普通与悬停颜色。模型推理强度滑杆在两个入口共用 `effortSlider.css`。 |

首屏加载样式内联了与主题相同的回退值，供主样式表加载前绘制。iOS 输入框的 16px 放大阈值、SVG 插画坐标、画布布局及第三方预览内容有各自的渲染单位。
