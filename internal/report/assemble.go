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

	// 1 结论
	verdict := opp.Verdict
	if verdict == "" {
		verdict = "暂未得出结论"
	}
	summary := Section{Key: "summary", Heading: "结论", Lead: verdictLead(verdict)}
	// 依据只保留可读的正文，去掉 D1/D5 这类内部代号。
	for _, r := range opp.Reasons {
		summary.Bullets = append(summary.Bullets, plainReason(r))
	}
	// 五维雷达图：issue #28 明确要求，与界面雷达图同一组维度。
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

	// 2 市场信号（证据摘要）
	demand := Section{Key: "demand", Heading: "市场信号"}
	zhihuCount := 0
	for _, ev := range in.Evidence {
		if ev.Source == "zhihu_search" || ev.Source == "hot" {
			zhihuCount++
		}
	}
	if zhihuCount > 0 {
		demand.Lead = fmt.Sprintf("知乎上找到 %d 条相关讨论，按热度摘录如下。", zhihuCount)
	} else {
		demand.Lead = "这次没取到知乎讨论，下面的判断只能参考公开资料。"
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
	wordsSec := Section{Key: "words", Heading: "用户在说什么"}
	if len(texts) == 0 {
		wordsSec.Lead = "这次没取到原文，跳过关键词分析。"
	} else {
		wordsSec.Lead = "把证据的标题和摘要放在一起看，用户反复提到这些："
		if len(insight.PainPoints) > 0 {
			wordsSec.Bullets = append(wordsSec.Bullets,
				"抱怨最多："+joinWords(insight.PainPoints, 5))
		}
		if len(insight.Selling) > 0 {
			wordsSec.Bullets = append(wordsSec.Bullets,
				"被夸得最多："+joinWords(insight.Selling, 5))
		}
		if len(insight.HotWords) > 0 {
			wordsSec.Bullets = append(wordsSec.Bullets,
				"高频词："+joinPlain(insight.HotWords, 6))
			// 词云：issue #28 明确要求，放在文字结论之后当视觉索引。
			chart := &Chart{Type: "words", Title: "高频词"}
			for _, wc := range insight.HotWords {
				chart.Labels = append(chart.Labels, wc.Word)
				chart.Values = append(chart.Values, float64(wc.Count))
			}
			wordsSec.Chart = chart
		}
	}
	doc.Sections = append(doc.Sections, wordsSec)

	// 3 竞争与供给：这里讲竞品，不摊供应商报价（那是供应链一节的事）。
	comp := Section{Key: "competition", Heading: "竞争与供给",
		Lead: competitionLead(opp.Scores.Competition)}
	for _, ev := range in.Evidence {
		if ev.Source != "global_search" {
			continue
		}
		comp.Evidence = append(comp.Evidence, EvidenceRef{
			Title: ev.Title, URL: ev.URL, Summary: ev.Snippet, CollectedAt: collectedAt(ev),
		})
		if len(comp.Evidence) >= 5 {
			break
		}
	}
	doc.Sections = append(doc.Sections, comp)

	// 4 成本结构
	cost := Section{Key: "cost", Heading: "成本结构"}
	if in.Cost == nil {
		cost.Lead = "还没做成本测算，所以这一节不给毛利结论。"
	} else {
		cb := in.Cost.Breakdown
		priceNote := ""
		if cb.PriceSource != "" {
			priceNote = "（定价来源：" + cb.PriceSource + "）"
		}
		cost.Lead = fmt.Sprintf("单台成本 ¥%.2f，按 ¥%.2f 定价%s，毛利率 %.0f%%。",
			cb.TotalCost, cb.Suggested, priceNote, cb.Margin*100)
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

	// 5 供应链：供应商报价对比
	supplySec := Section{Key: "supply", Heading: "供应链"}
	if len(in.Quotes) == 0 {
		supplySec.Lead = "还没有供应商报价。"
	} else {
		selected := ""
		for _, q := range in.Quotes {
			if q.Selected {
				selected = q.SupplierName
			}
		}
		if selected != "" {
			supplySec.Lead = fmt.Sprintf("目前选的是 %s，下面是各家总价对比。", selected)
		} else {
			supplySec.Lead = "还没定供应商，先看各家总价。"
		}
		if len(in.Comparison) > 0 {
			tbl := &Table{
				Headers: []string{"供应商", "单价", "总价", "交期", "说明"},
				Weights: []float64{1.2, 0.8, 1.35, 0.7, 2.4},
			}
			for _, c := range in.Comparison {
				tbl.Rows = append(tbl.Rows, []string{
					c.SupplierName, fmt.Sprintf("%.2f", c.UnitPrice),
					fmt.Sprintf("%.2f %s", c.Total, c.Currency),
					fmt.Sprintf("%d 天", c.LeadTimeDays), c.Reason,
				})
			}
			supplySec.Table = tbl
			chart := &Chart{Type: "price", Title: "各家总价"}
			for _, c := range in.Comparison {
				chart.Labels = append(chart.Labels, c.SupplierName)
				chart.Values = append(chart.Values, c.Total)
			}
			supplySec.Chart = chart
		}
	}
	doc.Sections = append(doc.Sections, supplySec)

	// 6 风险与下一步：写能直接照做的动作，不写"需线下核实"这类空话。
	risk := Section{Key: "risk", Heading: "风险与下一步",
		Lead: "上线前，下面几件事需要先做掉："}
	risk.Bullets = []string{
		"首批别压太多，300–500 台试水，卖得动再加单。",
		"拿 20 台给真实用户用两周，重点看清洗和售后反馈。",
		"把认证、头程、退货率按实际报价补齐，再复核一遍毛利。",
	}
	if len(insight.PainPoints) > 0 {
		risk.Bullets = append(risk.Bullets,
			"差评集中点是「"+insight.PainPoints[0].Word+"」，出货前先改掉。")
	}
	doc.Sections = append(doc.Sections, risk)

	// 条件章节：只由问答顾虑触发。
	cond := map[string]Section{
		"compliance": {Key: "compliance", Heading: "附：合规与认证",
			Lead: "认证按目标市场逐项确认，别等出货前才补：",
			Bullets: []string{
				"北美：FDA 食品接触材料、UL/ETL 电器安全。",
				"欧盟：CE、REACH、包装与电子废弃物指令。",
				"日本：PSE、食品卫生法。",
				"以第三方实验室的正式报价和周期为准。",
			}},
		"logistics": {Key: "logistics", Heading: "附：物流与包装",
			Lead: "头程和体积重会直接吃掉毛利，按实际渠道算一遍：",
			Bullets: []string{
				"量包装后的长宽高，算体积重，别只按实重报。",
				"海运按方、空运按公斤，各拿一份报价。",
				"把单台头程摊进成本，重新看一遍毛利率。",
			}},
		"aftersales": {Key: "aftersales", Heading: "附：售后与退换",
			Lead: "退换和备件是长期成本，规则先定好：",
			Bullets: []string{
				"列出易损件（密封圈、滤网等）和备件价。",
				"按 3% 和 5% 两档退货率各算一次毛利。",
				"写清保修期、退货运费谁承担。",
			}},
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
			sec.Lead = fmt.Sprintf("你提过「%s」，这里单独说清楚。%s", reason, sec.Lead)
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

// verdictLead 把内部结论词换成一句人话。
func verdictLead(verdict string) string {
	switch verdict {
	case "值得验证":
		return "建议推进：先小批量试单，卖得动再放量。"
	case "需进一步验证":
		return "可以继续看，但有几个点要先确认，别急着下单。"
	case "不建议":
		return "不建议投入，换一个品看。"
	default:
		return verdict + "。"
	}
}

// plainReason 去掉 "D1 需求热度 92：" 这类内部代号，只留正文。
func plainReason(reason string) string {
	if strings.HasPrefix(reason, "D") {
		if i := strings.Index(reason, "："); i > 0 {
			return strings.TrimSpace(reason[i+len("："):])
		}
	}
	return reason
}

// competitionLead 把竞争分换成一句判断（分数越高越拥挤）。
func competitionLead(score float64) string {
	switch {
	case score >= 70:
		return "同类产品已经很多，价格战会比较难受。"
	case score >= 40:
		return "同类产品不少，但还有做差异化的空间。"
	default:
		return "同类产品不多，供给端还有空位。"
	}
}

// joinPlain 只列词，不带次数（用于高频词一行）。
func joinPlain(items []WordCount, limit int) string {
	if limit > len(items) {
		limit = len(items)
	}
	parts := make([]string, 0, limit)
	for _, it := range items[:limit] {
		parts = append(parts, it.Word)
	}
	return strings.Join(parts, "、")
}

// nullToZero 把未测算的维度映射为 0（仅用于评分条的条长位置）。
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
