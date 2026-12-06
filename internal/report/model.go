// Package report 定义调研报告结构与 PDF 渲染。
//
// 结构定义与 docs/report-framework.md 一致：同一份 Document 同时服务屏幕与 PDF，
// 避免两处漂移。#7 先用假数据把版式调通，#8 接真数据时直接复用这些类型。
package report

// Document 是一份完整调研报告。
type Document struct {
	Title    string
	Meta     Meta
	Sections []Section
}

// Meta 是可回溯的元信息：评委最常问"这是什么时候的数据"。
type Meta struct {
	GeneratedAt string // ISO 时间，注入的可复现时间戳
	Keyword     string
	Market      string
	Source      string // 数据来源说明（知乎开放平台 / 离线快照）
	SnapshotAt  string // 数据快照时间
}

// Section 是一节内容。先给判断（Lead），再给支撑材料。
type Section struct {
	Key         string // summary / demand / competition / cost / supply / risk / compliance ...
	Heading     string
	Lead        string
	Metrics     []string // 结论章的关键数字，按同一行或并列展示
	Bullets     []string
	NextStep    string
	Table       *Table
	Chart       *Chart // 可选矢量图（雷达 / 成本 / 价格 / 词频）
	Evidence    []EvidenceRef
	Conditional bool // 由问答顾虑触发的条件章节
}

// Chart 是一张矢量图表。Type 决定绘制方式，其余字段是各图的统一数据载体：
//   - radar：Labels 五维名，Values 0–100；
//   - cost：Labels 成本项，Values 金额；
//   - price：Labels 供应商名，Values 价格；
//   - words：Labels 高频词，Values 词频。
type Chart struct {
	Type   string // radar / cost / price / words
	Title  string
	Labels []string
	Values []float64
	// Missing 标记某维度未测算（仅雷达使用）：该轴不按 0 画，
	// 避免把"未测算"误读成"极差得 0 分"。
	Missing []bool
}

// WordInsight 是一次文本洞察的结果：高频词、卖点词、痛点词。
// 全部来自证据的标题与摘要，不编造语料。
type WordInsight struct {
	HotWords   []WordCount // 评论高频词（先按覆盖文本数、再按出现次数）
	Selling    []WordCount // 卖点词（正面描述）
	PainPoints []WordCount // 痛点词（抱怨描述）
}

// WordCount 是一个词及其出现次数。
type WordCount struct {
	Word  string
	Count int
}

// Table 是简单表格：首行是表头，跨页时复制表头。
type Table struct {
	Headers []string
	Rows    [][]string
	// Weights 是可选的列宽权重（长度须等于列数）：长文本列分到更多宽度，
	// 避免等宽时备注被截断。为空时等宽。
	Weights []float64
	// Align 是可选的列对齐（left / right）；空项按 left 处理。
	Align []string
	// Note 是表下的口径说明，只在需要解释统计范围时填写。
	Note string
}

// EvidenceRef 可回溯到 opportunity_evidence.id 与原文链接。
type EvidenceRef struct {
	Title       string
	URL         string
	CollectedAt string
	Summary     string
}
