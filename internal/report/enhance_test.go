package report

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/rf-us/zhihai-radar/internal/domain"
	"github.com/rf-us/zhihai-radar/internal/store"
	"github.com/rf-us/zhihai-radar/internal/supply"
)

func TestAnalyzeWordsExtractsSellingAndPain(t *testing.T) {
	insight := AnalyzeWords([]string{
		"清洗麻烦但确实便携，性价比高",
		"滤网难拆，清洗麻烦，漏水",
		"小巧方便，好清洗，推荐",
	}, 8)
	if len(insight.PainPoints) == 0 {
		t.Fatal("应提取痛点词")
	}
	if len(insight.Selling) == 0 {
		t.Fatal("应提取卖点词")
	}
	joined := ""
	for _, w := range insight.PainPoints {
		joined += w.Word
	}
	if !strings.Contains(joined, "清洗麻烦") {
		t.Fatalf("痛点应含完整词「清洗麻烦」：%s", joined)
	}
	for _, w := range insight.HotWords {
		// 独立词「洗麻」是被长词覆盖的子串，不应作为词条出现；
		// 「好清洗」里的连续字符不算独立词条。
		if w.Word == "洗麻" || w.Word == "清洗麻" {
			t.Fatalf("高频词不应出现被长词覆盖的子串：%+v", insight.HotWords)
		}
	}
}

func TestAssembleChartsAndWordsSection(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	costValue := 80.0
	opp := store.Opportunity{
		Keyword: "便携咖啡机", Name: "便携咖啡机", CreatedAt: now,
		Scores: domain.Scores{
			Demand: 90, Pain: 70, Trend: 60, Competition: 20,
			Confidence: 1, Cost: &costValue, Overall: 78,
		},
		Verdict: "值得验证",
	}
	quotes := []supply.Quote{{
		ID: 1, SupplierName: "宁波金属", PartName: "外壳", UnitPrice: 10,
		Currency: "CNY", MOQ: 100, LeadTimeDays: 20, Selected: true,
	}}
	comp, err := supply.Compare(quotes, 1000)
	if err != nil {
		t.Fatal(err)
	}
	doc := Assemble(AssembleInput{
		Opportunity: opp, Now: now,
		Evidence: []store.Evidence{
			{Source: "zhihu_search", Title: "清洗麻烦但便携", Snippet: "好清洗，推荐"},
		},
		Cost: &store.CostRecord{
			BOM: []domain.CostLine{
				{PartName: "外壳", Qty: 1, UnitPrice: 28, LossRate: 3},
				{PartName: "滤网", Qty: 2, UnitPrice: 5, LossRate: 0},
			},
			Extras: domain.CostExtras{Packaging: 8},
		},
		Quotes: quotes, Comparison: comp,
	})

	// 四类图表：雷达（summary）、词云（words）、成本（cost）、价格（supply）。
	charts := map[string]*Chart{}
	for _, sec := range doc.Sections {
		if sec.Chart != nil {
			charts[sec.Chart.Type] = sec.Chart
		}
	}
	for _, typ := range []string{"radar", "words", "cost", "price"} {
		c := charts[typ]
		if c == nil || len(c.Values) == 0 || len(c.Labels) != len(c.Values) {
			t.Fatalf("缺少有效图表 %s：%+v", typ, c)
		}
	}
	// 成本构成要把 use_mode 与包装算进去。
	costChart := charts["cost"]
	if len(costChart.Values) != 3 {
		t.Fatalf("成本构成应有 3 项（外壳/滤网/包装）：%+v", costChart)
	}
	if costChart.Values[0] <= 28 || costChart.Values[2] != 8 {
		t.Fatalf("成本构成金额不对：%+v", costChart.Values)
	}
	// 文本洞察章节存在且带真实语料结论。
	found := false
	for _, sec := range doc.Sections {
		if sec.Key == "words" {
			found = true
			if len(sec.Bullets) == 0 {
				t.Fatal("有证据时文本洞察应给出结论")
			}
		}
	}
	if !found {
		t.Fatal("应含文本洞察章节")
	}
}

func TestRenderEnhancedPDFHasCharts(t *testing.T) {
	doc := sampleDoc()
	doc.Sections[0].Chart = &Chart{
		Type: "radar", Title: "五维评分",
		Labels: []string{"需求", "痛点", "趋势", "竞争", "成本"},
		Values: []float64{80, 70, 60, 30, 50},
	}
	doc.Sections[1].Chart = &Chart{
		Type: "words", Title: "高频词",
		Labels: []string{"便携", "清洗麻烦", "售后"}, Values: []float64{4, 3, 2},
	}
	doc.Sections[2].Chart = &Chart{
		Type: "cost", Title: "成本构成",
		Labels: []string{"外壳", "滤网", "包装"}, Values: []float64{28, 12, 8},
	}
	doc.Sections[3].Chart = &Chart{
		Type: "price", Title: "报价对比",
		Labels: []string{"甲供应商", "乙供应商"}, Values: []float64{9800, 11200},
	}
	res, err := Render(doc)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(res.PDF, []byte("%PDF-")) {
		t.Fatal("不是 PDF")
	}
	if res.Pages < 2 {
		t.Fatalf("含四类图表的报告应至少 2 页，实际 %d", res.Pages)
	}
	if res.MissingCount > 0 {
		t.Fatalf("图表文案不应触发缺字：%+v", res.MissingRunes)
	}
}

// 回归：成本未测算时雷达必须标 Missing，不能画成 0 分。
func TestAssembleMarksUnmeasuredCost(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	opp := store.Opportunity{
		Name: "x", CreatedAt: now,
		Scores: domain.Scores{Demand: 80, Pain: 60, Confidence: 0.8},
	}
	doc := Assemble(AssembleInput{Opportunity: opp, Now: now})
	var radar *Chart
	for _, sec := range doc.Sections {
		if sec.Chart != nil && sec.Chart.Type == "radar" {
			radar = sec.Chart
		}
	}
	if radar == nil {
		t.Fatal("应有雷达图")
	}
	if len(radar.Missing) != len(radar.Values) {
		t.Fatalf("Missing 与 Values 长度不一致：%d vs %d", len(radar.Missing), len(radar.Values))
	}
	// 五维顺序：需求/痛点/趋势/竞争/成本，成本是最后一个。
	if !radar.Missing[len(radar.Missing)-1] {
		t.Fatalf("成本未测算时最后一维应标 Missing：%+v", radar.Missing)
	}
	for i := 0; i < len(radar.Missing)-1; i++ {
		if radar.Missing[i] {
			t.Fatalf("第 %d 维有分数，不应标 Missing", i)
		}
	}

	// 有成本时不标 Missing。
	cv := 70.0
	opp.Scores.Cost = &cv
	doc2 := Assemble(AssembleInput{Opportunity: opp, Now: now})
	for _, sec := range doc2.Sections {
		if sec.Chart != nil && sec.Chart.Type == "radar" {
			if sec.Chart.Missing[len(sec.Chart.Missing)-1] {
				t.Fatal("有成本时不应标 Missing")
			}
		}
	}
}

// 回归：证据没有发布时间时，用快照日期兜底，不能写「时间未标注」。
func TestAssembleEvidenceTimeFallsBackToSnapshot(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	opp := store.Opportunity{Name: "x", CreatedAt: now, Scores: domain.Scores{Confidence: 0.8}}
	doc := Assemble(AssembleInput{
		Opportunity: opp, Now: now,
		Evidence: []store.Evidence{{Source: "zhihu_search", Title: "体验", Snippet: "清洗麻烦"}},
	})
	var got string
	for _, sec := range doc.Sections {
		if sec.Key == "demand" && len(sec.Evidence) > 0 {
			got = sec.Evidence[0].CollectedAt
		}
	}
	if got != "2026-11-30" {
		t.Fatalf("无发布时间时应用快照日期兜底，实际 %q", got)
	}
	if strings.Contains(got, "未标注") {
		t.Fatal("不应再出现「时间未标注」")
	}
}

// 回归：没有对话计划时，目标市场不能拿品类冒充。
func TestAssembleMarketNotCategory(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	opp := store.Opportunity{Name: "x", Category: "家居小家电", CreatedAt: now}
	doc := Assemble(AssembleInput{Opportunity: opp, Now: now})
	if doc.Meta.Market == "家居小家电" {
		t.Fatal("目标市场不能等于品类")
	}
	if doc.Meta.Market != "未标注" {
		t.Fatalf("无市场信息时应写未标注，实际 %q", doc.Meta.Market)
	}
}

// 回归：物流条件节要用成本里真实的包装/头程金额，而不是通用清单。
func TestConditionalLogisticsUsesCostExtras(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	opp := store.Opportunity{Name: "x", CreatedAt: now}
	doc := Assemble(AssembleInput{
		Opportunity: opp, Now: now, Sections: []string{"logistics"},
		Cost: &store.CostRecord{
			BOM:    []domain.CostLine{{PartName: "外壳", Qty: 1, UnitPrice: 10}},
			Extras: domain.CostExtras{Packaging: 8, Freight: 5},
		},
	})
	for _, sec := range doc.Sections {
		if sec.Key != "logistics" {
			continue
		}
		if !strings.Contains(sec.Lead, "8.00") || !strings.Contains(sec.Lead, "5.00") {
			t.Fatalf("物流节应引用实际包装/头程金额：%s", sec.Lead)
		}
		if strings.Contains(sec.Lead, "海运按方") {
			t.Fatalf("不应再列通用清单一：%s", sec.Lead)
		}
		return
	}
	t.Fatal("缺少物流条件节")
}

// 回归：证据池有几十条时，报告只抽 5 条典型，但开头要写明样本量。
func TestMarketSignalSamplesTypicalNotAll(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	opp := store.Opportunity{Name: "x", CreatedAt: now}
	var ev []store.Evidence
	for i := 0; i < 12; i++ {
		ev = append(ev, store.Evidence{
			Source: "zhihu_search", Title: fmt.Sprintf("讨论 %d", i),
			Snippet: "清洗麻烦", Rank: i + 1,
		})
	}
	doc := Assemble(AssembleInput{Opportunity: opp, Now: now, Evidence: ev})
	for _, sec := range doc.Sections {
		if sec.Key != "demand" {
			continue
		}
		if len(sec.Evidence) != 5 {
			t.Fatalf("市场信号应只抽 5 条典型，实际 %d 条", len(sec.Evidence))
		}
		if !strings.Contains(sec.Lead, "12 条") {
			t.Fatalf("开头应写明样本量 12 条：%s", sec.Lead)
		}
		return
	}
	t.Fatal("缺少市场信号节")
}
