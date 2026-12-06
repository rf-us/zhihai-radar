package report

import (
	"fmt"
	"slices"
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
	marketName := "未标注"
	if opp.Analysis != nil && opp.Analysis.Plan != nil && opp.Analysis.Plan.Market != "" {
		marketName = marketLabel(opp.Analysis.Plan.Market)
	}
	meta := Meta{
		GeneratedAt: now.UTC().Format(time.RFC3339),
		Keyword:     opp.Keyword,
		Market:      marketName,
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
	summary := Section{
		Key: "summary", Heading: "结论", Lead: verdict,
		Metrics: []string{
			fmt.Sprintf("综合分 %.2f / 100", opp.Scores.Overall),
			fmt.Sprintf("评分覆盖权重 %.0f%%", opp.Scores.Confidence*100),
		},
		NextStep: verdictLead(verdict),
	}
	if verdict == "需进一步验证" && in.Cost == nil {
		summary.NextStep = "先测算成本和毛利，再决定是否小批量试单。"
	}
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

	// 2 市场信号：报告只抽典型，不把采集池全倒出来。
	// 样本量如实写在开头——读者要知道结论背后的样本有多大。
	demand := Section{Key: "demand", Heading: "市场信号"}
	bySource := map[string]int{}
	for _, ev := range in.Evidence {
		bySource[ev.Source]++
	}
	total := len(in.Evidence)
	if total > 0 {
		var parts []string
		if n := bySource["zhihu_search"]; n > 0 {
			parts = append(parts, fmt.Sprintf("知乎搜索 %d", n))
		}
		if n := bySource["hot"]; n > 0 {
			parts = append(parts, fmt.Sprintf("热榜 %d", n))
		}
		if n := bySource["global_search"]; n > 0 {
			parts = append(parts, fmt.Sprintf("全网 %d", n))
		}
		sourceNote := ""
		if len(parts) > 0 {
			sourceNote = "（" + strings.Join(parts, "、") + "）"
		}
		demand.Lead = fmt.Sprintf("%s 共采集 %d 条%s。", meta.SnapshotAt, total, sourceNote)
	} else {
		demand.Lead = "这次没取到讨论，下面的判断只能参考公开资料。"
	}
	const typical = 5 // 只抽典型：证据池可能几十条，报告不逐条堆
	for _, ev := range in.Evidence {
		if ev.Source != "zhihu_search" && ev.Source != "hot" {
			continue
		}
		demand.Evidence = append(demand.Evidence, EvidenceRef{
			Title: ev.Title, URL: ev.URL, Summary: ev.Snippet,
			CollectedAt: collectedAt(ev, meta.SnapshotAt),
		})
		if len(demand.Evidence) >= typical {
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
	insight := analyzeWords(texts, 8, opp.Keyword)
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
		if len(insight.Selling) > 0 && len(insight.PainPoints) > 0 {
			wordsSec.Lead = fmt.Sprintf("卖点是%s，麻烦在%s。", insight.Selling[0].Word, insight.PainPoints[0].Word)
		}
		if len(insight.HotWords) > 0 {
			wordsSec.Table = &Table{
				Headers: []string{"高频词", "次数"},
				Weights: []float64{3, 2},
				Align:   []string{"left", "right"},
				Note:    fmt.Sprintf("统计范围：本次采集的证据标题与摘要，共 %d 条。", len(in.Evidence)),
			}
			words := slices.Clone(insight.HotWords)
			slices.SortStableFunc(words, func(first, second WordCount) int { return second.Count - first.Count })
			for _, item := range words {
				wordsSec.Table.Rows = append(wordsSec.Table.Rows, []string{item.Word, fmt.Sprint(item.Count)})
			}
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
	// 供需对比：两个分数放一起才有意义。
	gap := opp.Scores.Demand - opp.Scores.Competition
	note := "供需接近，要靠差异化"
	if gap >= 40 {
		note = "需求明显强于供给，窗口期还在"
	} else if gap >= 15 {
		note = "需求略强于供给"
	}
	comp.Bullets = append(comp.Bullets,
		fmt.Sprintf("需求热度 %.0f、竞争供给 %.0f：%s。", opp.Scores.Demand, opp.Scores.Competition, note))
	// D4 的评分依据（去掉内部代号）。
	for _, r := range opp.Reasons {
		if strings.HasPrefix(r, "D4") {
			comp.Bullets = append(comp.Bullets, plainReason(r))
			break
		}
	}
	for _, ev := range in.Evidence {
		if ev.Source != "global_search" {
			continue
		}
		comp.Evidence = append(comp.Evidence, EvidenceRef{
			Title: ev.Title, URL: ev.URL, Summary: ev.Snippet, CollectedAt: collectedAt(ev, meta.SnapshotAt),
		})
		if len(comp.Evidence) >= 5 {
			break
		}
	}
	switch {
	case len(comp.Evidence) == 0:
		comp.Bullets = append(comp.Bullets, "海外测评没有取到，竞品价格带和卖点无法判断。")
	case len(comp.Evidence) < 3:
		comp.Bullets = append(comp.Bullets,
			fmt.Sprintf("海外测评只找到 %d 条，竞品覆盖不足，这部分结论偏弱。", len(comp.Evidence)))
	default:
		comp.Bullets = append(comp.Bullets,
			fmt.Sprintf("海外测评 %d 条，可作为竞品价格和卖点的参考。", len(comp.Evidence)))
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

	// 6 风险与下一步：只陈述"缺什么"和"证据里出现了什么"，
	// 不编放之四海皆准的动作建议（那正是报告显得像模板的原因）。
	risk := Section{Key: "risk", Heading: "风险与下一步",
		Lead: "还有几处没底，先补这些再决策："}
	if in.Cost == nil {
		risk.Bullets = append(risk.Bullets, "成本没测算，毛利现在是不确定的。")
	} else if m := in.Cost.Breakdown.Margin; m < 0.4 {
		risk.Bullets = append(risk.Bullets,
			fmt.Sprintf("毛利率 %.0f%%，低于 40%% 的安全线，定价或成本要再压一压。", m*100))
	}
	if len(in.Quotes) == 0 {
		risk.Bullets = append(risk.Bullets, "没有供应商报价，交期和起订量都还没数。")
	} else {
		selected, maxLead := false, 0
		for _, q := range in.Quotes {
			if q.Selected {
				selected = true
			}
			if q.LeadTimeDays > maxLead {
				maxLead = q.LeadTimeDays
			}
		}
		if !selected {
			risk.Bullets = append(risk.Bullets, "报价还没选定，成本和交期都没有最终数。")
		}
		if maxLead > 30 {
			risk.Bullets = append(risk.Bullets,
				fmt.Sprintf("最长交期 %d 天，备货要提前，别等断货才下单。", maxLead))
		}
	}
	if n := len(in.Evidence); n < 20 {
		risk.Bullets = append(risk.Bullets,
			fmt.Sprintf("样本只有 %d 条，结论先当参考，别当普查。", n))
	}
	if len(insight.PainPoints) > 0 {
		parts := make([]string, 0, 4)
		afterSales := 0
		for i, wc := range insight.PainPoints {
			if i < 4 {
				parts = append(parts, fmt.Sprintf("%s %d 次", wc.Word, wc.Count))
			}
			switch wc.Word {
			case "售后", "退货", "保修", "漏水", "故障", "坏了", "不耐用":
				afterSales += wc.Count
			}
		}
		sentence := "证据里反复提到：" + strings.Join(parts, "、")
		if afterSales >= 3 {
			sentence += fmt.Sprintf("，其中售后/漏水类共 %d 次", afterSales)
		}
		risk.Bullets = append(risk.Bullets, sentence+"，出货前确认这些问题是否已解决。")
	}
	// 头程涨价的毛利敏感性：只看头程，给一个可感知的幅度。
	if in.Cost != nil {
		e := in.Cost.Extras
		cb := in.Cost.Breakdown
		if e.Freight > 0 && cb.Suggested > 0 {
			delta := e.Freight * 0.2
			net := cb.Suggested * (1 - e.CommissionRate/100)
			oldM := (net - cb.TotalCost) / cb.Suggested
			newM := (net - (cb.TotalCost + delta)) / cb.Suggested
			if oldM-newM >= 0.005 {
				risk.Bullets = append(risk.Bullets,
					fmt.Sprintf("头程涨 20%%（+¥%.2f）时，毛利率从 %.0f%% 降到 %.0f%%。",
						delta, oldM*100, newM*100))
			}
		}
	}
	// 证据新鲜度：最旧一条距今超过 45 天，就提醒近期变化没覆盖。
	oldest := 0
	for _, ev := range in.Evidence {
		if ev.PublishedAt == nil {
			continue
		}
		if days := int(now.Sub(*ev.PublishedAt).Hours() / 24); days > oldest {
			oldest = days
		}
	}
	if oldest > 45 {
		risk.Bullets = append(risk.Bullets,
			fmt.Sprintf("最旧一条证据是 %d 天前，最近的市场变化没有覆盖。", oldest))
	}
	if len(risk.Bullets) == 0 {
		risk.Bullets = []string{"成本、报价、证据都齐了；剩下的是线下打样和小批量试单。"}
	}
	doc.Sections = append(doc.Sections, risk)

	// 条件章节：只由问答顾虑触发；内容按市场、成本与证据生成，
	// 不再贴一份放之四海皆准的清单。保留一句触发说明（issue #8）。
	triggerLabel := map[string]string{
		"compliance": "认证门槛", "logistics": "物流成本", "aftersales": "售后退换",
	}
	for _, key := range in.Sections {
		sec, ok := conditionalSection(key, in, insight, meta.Market)
		if !ok {
			continue
		}
		reason := triggerLabel[key]
		if reason == "" {
			reason = key
		}
		sec.Lead = "你提到" + reason + "。" + sec.Lead
		doc.Sections = append(doc.Sections, sec)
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

// collectedAt 返回证据的可展示时间：优先原文发布时间，缺失时用本次快照日期
// 兜底——"时间未标注"在报告里等于没交代数据是哪天的。
func collectedAt(ev store.Evidence, snapshot string) string {
	if ev.PublishedAt != nil {
		return ev.PublishedAt.UTC().Format("2006-01-02")
	}
	return snapshot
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

// conditionalSection 按顾虑生成条件章节；缺数据时直说缺，不列通用清单。
func conditionalSection(key string, in AssembleInput, insight WordInsight, marketLabel string) (Section, bool) {
	switch key {
	case "compliance":
		sec := Section{Key: "compliance", Heading: "合规与认证", Conditional: true,
			Lead: "目标市场是" + marketLabel + "。按品类可能要过的认证："}
		code := ""
		if in.Opportunity.Analysis != nil && in.Opportunity.Analysis.Plan != nil {
			code = in.Opportunity.Analysis.Plan.Market
		}
		switch code {
		case "na":
			sec.Bullets = []string{
				"FDA 食品接触材料（接触食品的部件）",
				"UL/ETL（带电产品）",
				"FDA 注册还需要美国代理人（US Agent）。",
			}
		case "eu":
			sec.Bullets = []string{
				"CE",
				"REACH",
				"包装与电子废弃物指令（如适用）",
				"CE 需要欧盟授权代表和符合性声明（DoC）。",
			}
		case "jp":
			sec.Bullets = []string{
				"PSE（带电产品）",
				"食品卫生法（接触食品的部件）",
				"进口需要日本国内的责任人。",
			}
		case "sea":
			sec.Bullets = []string{"按目的国确认，例如印尼 SNI、泰国 TISI"}
		default:
			sec.Lead = "目标市场没有内置认证清单，需要按目的国确认。"
		}
		if len(sec.Bullets) > 0 {
			sec.Bullets = append(sec.Bullets, "报告里没有实测认证进度，这块需要线下确认。")
		}
		return sec, true

	case "logistics":
		sec := Section{Key: "logistics", Heading: "物流与包装", Conditional: true}
		if in.Cost == nil {
			sec.Lead = "成本里还没算包装和头程，物流费用目前是空的。"
			sec.Bullets = []string{
				"先按实际包装尺寸算体积重，再拿海运和空运各一份报价。",
				"物流费用进成本之前，毛利结论都只能当估算。",
			}
			return sec, true
		}
		e := in.Cost.Extras
		cb := in.Cost.Breakdown
		parts := make([]string, 0, 2)
		if e.Packaging > 0 {
			parts = append(parts, fmt.Sprintf("包装 ¥%.2f", e.Packaging))
		}
		if e.Freight > 0 {
			parts = append(parts, fmt.Sprintf("头程 ¥%.2f", e.Freight))
		}
		extra := e.Packaging + e.Freight
		if len(parts) == 0 {
			sec.Lead = "成本里没有包装和头程金额，物流费用是空的。"
			sec.Bullets = []string{"补上包装和头程报价之前，毛利只能算个大概。"}
			return sec, true
		}
		sec.Lead = strings.Join(parts, "、") + " 已算进单台成本。"
		if cb.TotalCost > 0 {
			sec.Bullets = append(sec.Bullets,
				fmt.Sprintf("两项合计 ¥%.2f，占单台成本 %.0f%%。", extra, extra/cb.TotalCost*100))
		}
		if cb.Suggested > 0 {
			sec.Bullets = append(sec.Bullets,
				fmt.Sprintf("占售价：包装 %.0f%%、头程 %.0f%%，对定价影响不大。",
					e.Packaging/cb.Suggested*100, e.Freight/cb.Suggested*100))
		}
		if e.Freight > 0 && cb.TotalCost > 0 && cb.Suggested > 0 {
			net := cb.Suggested * (1 - e.CommissionRate/100)
			m50 := (net - (cb.TotalCost + e.Freight*0.5)) / cb.Suggested
			m100 := (net - (cb.TotalCost + e.Freight)) / cb.Suggested
			sec.Bullets = append(sec.Bullets,
				fmt.Sprintf("头程涨 50%%时毛利率降到 %.0f%%，涨一倍降到 %.0f%%，有缓冲。", m50*100, m100*100))
		}
		sec.Bullets = append(sec.Bullets, "体积重还没按实际渠道量，换包装或换渠道后要重算。")
		return sec, true

	case "aftersales":
		sec := Section{Key: "aftersales", Heading: "售后与退换", Conditional: true}
		hits := make([]string, 0, 3)
		for _, wc := range insight.PainPoints {
			switch wc.Word {
			case "售后", "退货", "保修", "漏水", "故障", "坏了", "不耐用":
				hits = append(hits, fmt.Sprintf("%s %d 次", wc.Word, wc.Count))
			}
			if len(hits) >= 3 {
				break
			}
		}
		if len(hits) > 0 {
			sec.Lead = "证据里提到 " + strings.Join(hits, "、") + "，售后是会被追着问的点。"
		} else {
			sec.Lead = "证据里没有集中提到售后问题，但不代表不会遇到。"
		}
		if in.Cost != nil {
			cb := in.Cost.Breakdown
			if price := cb.Suggested; price > 0 {
				sec.Bullets = append(sec.Bullets,
					fmt.Sprintf("按 1000 台算，3%% 退货约 30 台、货值 ¥%.0f；5%% 约 50 台、货值 ¥%.0f。",
						30*price, 50*price))
				if gross := cb.Margin * price * 1000; gross > 0 {
					sec.Bullets = append(sec.Bullets,
						fmt.Sprintf("3%% 的退货货值约占预期毛利 %.0f%%。", 30*price/gross*100))
				}
			}
		}
		sec.Bullets = append(sec.Bullets, "保修期、退货运费谁承担、备件怎么供，这三条要先定。")
		return sec, true
	}
	return Section{}, false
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
