package report

import (
	"fmt"
	"strings"
	"time"

	"github.com/rf-us/zhihai-radar/internal/dialogue"
	"github.com/rf-us/zhihai-radar/internal/domain"
	"github.com/rf-us/zhihai-radar/internal/store"
	"github.com/rf-us/zhihai-radar/internal/supply"
)

// AssembleInput 是报告组装所需的全部已落库数据。
type AssembleInput struct {
	Opportunity store.Opportunity
	Evidence    []store.Evidence
	Cost        *store.CostRecord
	Quotes      []supply.Quote
	Comparison  []supply.Comparison
	// Sections 是条件章节 key（compliance / logistics / aftersales），来自问答顾虑。
	Sections []string
	// Now 由调用方注入，保证可复现；为零时用机会的创建时间。
	Now time.Time
}

// Assemble 把已落库数据组装成报告文档。
//
// 规则与 docs/report-framework.md 一致：
//   - 先结论后数据：每节 Lead 是判断，Table/证据是支撑；
//   - 无数据不编：缺失维度写"未测算"，不用 0 冒充；
//   - 证据可回溯：每条带 URL 与采集时间；
//   - 条件章节只由 Sections 触发。
func Assemble(in AssembleInput) Document {
	opp := in.Opportunity
	opp.Reasons = opp.ReasonsWithCost(in.Cost)
	now := in.Now
	if now.IsZero() {
		now = opp.CreatedAt
	}
	if now.IsZero() {
		now = time.Now()
	}

	snapshotAt := opp.CreatedAt
	if snapshotAt.IsZero() {
		snapshotAt = now
	}
	meta := Meta{
		GeneratedAt: now.UTC().Format(time.RFC3339),
		Keyword:     opp.Keyword,
		Market:      opp.Category,
		Source:      "知乎开放平台 + 离线快照",
		SnapshotAt:  snapshotAt.UTC().Format("2006-01-02"),
	}
	if opp.Analysis != nil {
		switch opp.Analysis.Mode {
		case "fixture":
			meta.Source = "离线快照"
		case "zhihu":
			meta.Source = "知乎开放平台"
		}
		if plan := opp.Analysis.Plan; plan != nil && plan.Market != "" {
			meta.Market = marketLabel(plan.Market)
		}
	}
	doc := Document{
		Title: opp.Name + " 出海选品调研报告",
		Meta:  meta,
	}

	// 1 结论摘要
	verdict := opp.Verdict
	if verdict == "" {
		verdict = "未出结论"
	}
	lead := fmt.Sprintf("综合分 %.2f（覆盖权重 %.0f%%），结论：%s。",
		opp.Scores.Overall, opp.Scores.Confidence*100, verdict)
	summary := Section{Key: "summary", Heading: "一、结论摘要", Lead: lead}
	// Lead 只给结论，依据全部放 Bullets；不再把第一条理由重复拼进 Lead。
	for _, r := range opp.Reasons {
		summary.Bullets = append(summary.Bullets, r)
	}
	// 五维雷达图：与界面同一组分数与配色语义，放在结论之后当"一眼看懂"。
	summary.Chart = &Chart{
		Type: "radar", Title: "五维评分",
		Labels: []string{"需求热度", "痛点强度", "趋势信号", "竞争供给", "成本可行性"},
		Values: []float64{
			opp.Scores.Demand, opp.Scores.Pain, opp.Scores.Trend,
			opp.Scores.Competition, nullToZero(opp.Scores.Cost),
		},
		Missing: []bool{false, false, false, false, opp.Scores.Cost == nil},
	}
	doc.Sections = append(doc.Sections, summary)

	// 2 需求与痛点（D1/D2 + 证据）
	demand := Section{
		Key: "demand", Heading: "二、需求与痛点",
		Lead: fmt.Sprintf("D1 需求热度 %.0f，D2 痛点强度 %.0f；以下证据均可点开原文。", opp.Scores.Demand, opp.Scores.Pain),
	}
	for _, ev := range in.Evidence {
		if ev.Source != "zhihu_search" && ev.Source != "hot" {
			continue
		}
		demand.Evidence = append(demand.Evidence, EvidenceRef{
			Title: ev.Title, URL: ev.URL, Summary: ev.Snippet,
			CollectedAt: collectedAt(ev),
		})
		if len(demand.Evidence) >= 8 {
			break
		}
	}
	if len(demand.Evidence) == 0 {
		demand.Lead += " 本次未取到知乎证据。"
	}
	doc.Sections = append(doc.Sections, demand)

	// 2.5 文本洞察：评论/市场关键词、卖点词、痛点词。
	// 语料只取证据标题与摘要，不编造；无证据时给"未取到文本"的诚实说明。
	texts := make([]string, 0, len(in.Evidence)*2)
	for _, ev := range in.Evidence {
		if ev.Title != "" {
			texts = append(texts, ev.Title)
		}
		if ev.Snippet != "" {
			texts = append(texts, ev.Snippet)
		}
	}
	insight := AnalyzeWords(texts, 8)
	wordsSec := Section{Key: "words", Heading: "三、文本洞察：用户都在说什么"}
	if len(texts) == 0 {
		wordsSec.Lead = "本次未取到原文文本，故不做关键词分析。"
	} else {
		wordsSec.Lead = fmt.Sprintf("基于 %d 条证据的标题与摘要，提取高频词、卖点词与痛点词。", len(in.Evidence))
		if len(insight.PainPoints) > 0 {
			wordsSec.Bullets = append(wordsSec.Bullets,
				"用户高频抱怨："+joinWords(insight.PainPoints, 5))
		}
		if len(insight.Selling) > 0 {
			wordsSec.Bullets = append(wordsSec.Bullets,
				"被反复提及的卖点："+joinWords(insight.Selling, 5))
		}
		// 高频词用词云图呈现。
		if len(insight.HotWords) > 0 {
			chart := &Chart{Type: "words", Title: "高频词"}
			for _, wc := range insight.HotWords {
				chart.Labels = append(chart.Labels, wc.Word)
				chart.Values = append(chart.Values, float64(wc.Count))
			}
			wordsSec.Chart = chart
		}
	}
	doc.Sections = append(doc.Sections, wordsSec)

	// 3 竞争格局（D4 + 竞品表）
	comp := Section{Key: "competition", Heading: "四、竞争格局",
		Lead: fmt.Sprintf("D4 竞争供给 %.0f（越高越不推荐）。", opp.Scores.Competition)}
	if len(in.Comparison) > 0 {
		// 备注列是长文本（推荐理由），给它更大权重；总价列要放得下
		// 「10600.00 CNY」，否则会被截成「10600.00 C…」。
		tbl := &Table{
			Headers: []string{"供应商", "单价", "总价", "交期", "备注"},
			Weights: []float64{1.2, 0.8, 1.35, 0.7, 2.4},
		}
		for _, c := range in.Comparison {
			tbl.Rows = append(tbl.Rows, []string{
				c.SupplierName, fmt.Sprintf("%.2f", c.UnitPrice),
				fmt.Sprintf("%.2f %s", c.Total, c.Currency),
				fmt.Sprintf("%d 天", c.LeadTimeDays), c.Reason,
			})
		}
		comp.Table = tbl
	} else {
		comp.Lead += " 供应链数据未测算。"
	}
	doc.Sections = append(doc.Sections, comp)

	// 4 成本与定价（D5 + BOM 表）
	cost := Section{Key: "cost", Heading: "五、成本与定价"}
	if in.Cost == nil {
		cost.Lead = "D5 未测算：本次不给成本结论。补齐成本后可重新生成报告。"
	} else {
		cb := in.Cost.Breakdown
		// D5 分数以落库的 Scores.Cost 为准（雷达、ReasonsWithCost 同源）；
		// Breakdown.Score 只在旧数据缺失时兜底，避免同一份报告里出现两个分数。
		score := cb.Score
		if opp.Scores.Cost != nil {
			score = *opp.Scores.Cost
		}
		cost.Lead = fmt.Sprintf("D5 %.2f：单台成本 ¥%.2f，建议售价 ¥%.2f（%s），毛利 %.2f%%。",
			score, cb.TotalCost, cb.Suggested, cb.PriceSource, cb.Margin*100)
		tbl := &Table{Headers: []string{"零件", "数量", "单价", "损耗率", "计费方式"}}
		for _, line := range in.Cost.BOM {
			mode := "每台"
			if line.UseMode == 1 {
				mode = fmt.Sprintf("每 %.0f 台 1 个", line.Qty)
			}
			tbl.Rows = append(tbl.Rows, []string{
				line.PartName, fmt.Sprintf("%.2f", line.Qty),
				fmt.Sprintf("%.2f", line.UnitPrice),
				fmt.Sprintf("%.0f%%", line.LossRate), mode,
			})
		}
		cost.Table = tbl
		// 成本构成：BOM 各零件 + 包装/头程的单台成本，画成构成图。
		if chart := costChart(in.Cost); chart != nil {
			cost.Chart = chart
		}
	}
	doc.Sections = append(doc.Sections, cost)

	// 5 供应链方案（多供应商对比表）
	supplySec := Section{Key: "supply", Heading: "六、供应链方案"}
	if len(in.Quotes) == 0 {
		supplySec.Lead = "暂无供应商报价。"
	} else {
		selected := ""
		for _, q := range in.Quotes {
			if q.Selected {
				selected = q.SupplierName
			}
		}
		if selected != "" {
			supplySec.Lead = fmt.Sprintf("已选定：%s。以下为全部报价对比（示例数据以现场说明为准）。", selected)
		} else {
			supplySec.Lead = "尚未选定供应商。以下为报价对比。"
		}
		tbl := &Table{Headers: []string{"供应商", "零件", "单价", "MOQ", "交期"}}
		for _, q := range in.Quotes {
			tbl.Rows = append(tbl.Rows, []string{
				q.SupplierName, q.PartName, fmt.Sprintf("%.2f %s", q.UnitPrice, q.Currency),
				fmt.Sprintf("%d", q.MOQ), fmt.Sprintf("%d 天", q.LeadTimeDays),
			})
		}
		supplySec.Table = tbl
		// 报价对比：取比价结果的总价画柱状图，推荐项在最前。
		if len(in.Comparison) > 0 {
			chart := &Chart{Type: "price", Title: "报价总价对比"}
			for _, c := range in.Comparison {
				chart.Labels = append(chart.Labels, c.SupplierName)
				chart.Values = append(chart.Values, c.Total)
			}
			supplySec.Chart = chart
		}
	}
	doc.Sections = append(doc.Sections, supplySec)

	// 6 风险与下一步
	risk := Section{Key: "risk", Heading: "七、风险与下一步",
		Lead: "以下假设尚未验证，需要线下核实。"}
	for _, r := range opp.Reasons {
		if strings.Contains(r, "未测算") || strings.Contains(r, "未取到") {
			risk.Bullets = append(risk.Bullets, r)
		}
	}
	if len(risk.Bullets) == 0 {
		risk.Bullets = []string{"核实目标市场认证要求", "确认供应商 MOQ 与交期", "实测长期使用的可靠性"}
	}
	doc.Sections = append(doc.Sections, risk)

	// 条件章节：只由问答顾虑触发。
	cond := map[string]Section{
		"compliance": {Key: "compliance", Heading: "附 A、合规与认证",
			Lead:    "目标市场认证要求需按品类与当地法规核实；本报告不替代合规意见。",
			Bullets: []string{"核对食品接触/电气安全等适用标准", "确认标签与说明书语言要求"}},
		"logistics": {Key: "logistics", Heading: "附 B、物流与包装",
			Lead:    "体积重与头程成本显著影响毛利，需按实际渠道复核。",
			Bullets: []string{"测量包装后体积重", "对比海运/空运头程报价"}},
		"aftersales": {Key: "aftersales", Heading: "附 C、售后与退换",
			Lead:    "备件策略与退换率决定长期成本。",
			Bullets: []string{"梳理易损件清单", "估算退货率对毛利的影响"}},
	}
	// 触发原因标签：让读者知道为什么多出这一节（issue #8 验收）。
	triggerLabel := map[string]string{
		"compliance": "认证门槛", "logistics": "物流成本", "aftersales": "售后退换",
	}
	for _, key := range in.Sections {
		if sec, ok := cond[key]; ok {
			sec.Conditional = true
			reason := triggerLabel[key]
			if reason == "" {
				reason = key
			}
			sec.Lead = fmt.Sprintf("因你提到「%s」而加开本节。%s", reason, sec.Lead)
			doc.Sections = append(doc.Sections, sec)
		}
	}
	return doc
}

func marketLabel(value string) string {
	for _, question := range dialogue.Questions() {
		if question.Key != "market" {
			continue
		}
		for _, option := range question.Options {
			if option.Value == value {
				return option.Label
			}
		}
	}
	return value
}

func collectedAt(ev store.Evidence) string {
	if ev.PublishedAt == nil {
		return "时间未标注"
	}
	return ev.PublishedAt.UTC().Format("2006-01-02")
}

// nullToZero 把未测算的维度映射为 0（仅用于画雷达图的顶点位置）。
// 结论文字里仍如实写"未测算"，不把 0 当成真实分数。
func nullToZero(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

// costChart 按 BOM 行给出成本构成（每件单台成本），合并包装与头程。
func costChart(rec *store.CostRecord) *Chart {
	if rec == nil || len(rec.BOM) == 0 {
		return nil
	}
	chart := &Chart{Type: "cost", Title: "单台成本构成"}
	for _, line := range rec.BOM {
		per := line.Qty
		if line.UseMode == 1 && line.Qty > 0 {
			per = 1 / line.Qty
		}
		name := strings.TrimSpace(line.PartName)
		if name == "" {
			continue
		}
		chart.Labels = append(chart.Labels, name)
		chart.Values = append(chart.Values, line.UnitPrice*per*(1+line.LossRate/100))
	}
	if e := rec.Extras; e.Packaging > 0 || e.Freight > 0 {
		if e.Packaging > 0 {
			chart.Labels = append(chart.Labels, "包装")
			chart.Values = append(chart.Values, e.Packaging)
		}
		if e.Freight > 0 {
			chart.Labels = append(chart.Labels, "头程")
			chart.Values = append(chart.Values, e.Freight)
		}
	}
	if len(chart.Values) == 0 {
		return nil
	}
	return chart
}

// joinWords 把词频转成「词（N 次）」的逗号串，用于 Bullets。
func joinWords(items []WordCount, limit int) string {
	if limit > len(items) {
		limit = len(items)
	}
	parts := make([]string, 0, limit)
	for _, it := range items[:limit] {
		parts = append(parts, fmt.Sprintf("%s（%d 次）", it.Word, it.Count))
	}
	return strings.Join(parts, "、")
}

// 确保 domain 被引用（CostLine 通过 CostRecord 间接使用，这里显式占位避免误删）。
var _ = domain.CostLine{}
