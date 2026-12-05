# 参考与取舍（报告页设计小样）

## 查了什么（2026-12-04）
- NN/g《Table of Contents: The Ultimate Design Guide》：侧栏目录应 sticky，正文才是主角；正文内嵌目录通常不 sticky，避免被误认成全站导航。
- Microsoft SSRS「document map」：报告阅读器的侧栏大纲是成熟范式，可点击跳转、可收起。
- Notion 2.40：长文用悬浮右侧目录，桌面优先、按需出现。
- ENVY Design TOC 模式库：sticky sidebar / collapsible / reading-progress 是长文导航的常见组合。

## 借了哪层
- **控件结构**：借「sticky 目录 + 正文主体 + 当前章节高亮」；不借 SSRS 的工具栏。
- **状态机**：目录有默认/当前/已读三态；点击跳章节并更新高亮；不借 Notion 的 hover 才出现（键盘不可达）。
- **交互时序**：点击目录 → 滚动到对应章节；采纳入口固定在决策页底部，不被目录抢走。
- **动效**：仅 120ms 滚动与高亮过渡，`prefers-reduced-motion` 下立即到位。

## 没借什么
- 不引入任何组件库；按 DESIGN.md 只用 `var(--token)`、圆角 6/8/12、正文 14px/1.65。
- 不搬 Notion/Stripe 的品牌色和字体。
- 不改 PDF 生成链（仍是纯 Go/gopdf）；小样只演示前端呈现，数据取真实报告文本。
- 不动五维配色、七节报告结构、采纳入口定位（DESIGN.md 冻结项）。
