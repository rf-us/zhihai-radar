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

func TestAnalyzeWordsPreservesRepeatedProductName(t *testing.T) {
	texts := []string{"选便携咖啡机", "便携咖啡机", "咖啡机", "咖啡机"}
	words := analyzeWords(texts, 8, "便携咖啡机").HotWords
	if len(words) != 2 || words[0] != (WordCount{Word: "便携咖啡机", Count: 2}) || words[1].Word != "咖啡机" {
		t.Fatalf("完整品名与独立出现的词应同时保留：%+v", words)
	}
}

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

// 碎片词回归（review 发现）："便携咖啡机"多次出现时，其子串"携咖啡"
// 频次与长词相同、独立 0 次，不应入选；而"咖啡机"另有独立提及则保留。
func TestAnalyzeWordsDropsFragments(t *testing.T) {
	insight := AnalyzeWords([]string{
		"便携咖啡机很好用",
		"便携咖啡机值得买",
		"咖啡机销量高",
		"咖啡机热度不错",
	}, 8)
	has := func(word string) bool {
		for _, w := range insight.HotWords {
			if w.Word == word {
				return true
			}
		}
		return false
	}
	if has("携咖啡") {
		t.Fatalf("碎片词「携咖啡」不应入选：%+v", insight.HotWords)
	}
	if !has("便携咖啡机") {
		t.Fatalf("完整词「便携咖啡机」应保留：%+v", insight.HotWords)
	}
	if !has("咖啡机") {
		t.Fatalf("有独立提及的「咖啡机」应保留：%+v", insight.HotWords)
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

	charts := map[string]*Chart{}
	for _, sec := range doc.Sections {
		if sec.Chart != nil {
			charts[sec.Chart.Type] = sec.Chart
		}
	}
	for _, typ := range []string{"radar", "cost", "price"} {
		c := charts[typ]
		if c == nil || len(c.Values) == 0 || len(c.Labels) != len(c.Values) {
			t.Fatalf("缺少有效图表 %s：%+v", typ, c)
		}
	}
	if charts["words"] == nil || charts["words"].Title != "高频词" {
		t.Fatalf("词云应有标题：%+v", charts["words"])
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
			if sec.Chart == nil || sec.Table == nil || len(sec.Table.Rows) == 0 || len(sec.Table.Rows[0]) != 2 {
				t.Fatalf("高频词应包含词云与带次数的词表：%+v", sec)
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

// 回归：分页统计可用——表头不与首行跨页，末页不能只剩一两行。
func TestRenderLayoutStats(t *testing.T) {
	doc := sampleDoc()
	// 加一张 40 行的长表，强制跨页，检验表头重复与末页填充。
	rows := make([][]string, 0, 40)
	for i := 0; i < 40; i++ {
		rows = append(rows, []string{fmt.Sprintf("零件%02d", i), "1", "12.50", "5%", "13.13"})
	}
	doc.Sections = append(doc.Sections, Section{
		Key: "appendix", Heading: "完整用料",
		Table: &Table{Headers: []string{"零件", "数量", "单价", "损耗率", "小计"}, Rows: rows},
	})
	res, err := Render(doc)
	if err != nil {
		t.Fatal(err)
	}
	if res.SplitTableHeaders != 0 {
		t.Fatalf("表头不应与首行跨页，实际 %d 次", res.SplitTableHeaders)
	}
	if res.Pages > 1 && res.LastPageFill < 0.35 {
		t.Fatalf("末页填充率过低（孤页）：%.2f，pages=%d", res.LastPageFill, res.Pages)
	}
}

func TestPageFillBounds(t *testing.T) {
	if got := pageFill(marginT); got != 0 {
		t.Fatalf("内容顶到上边距应为 0，实际 %.2f", got)
	}
	if got := pageFill(pageH - marginB); got != 1 {
		t.Fatalf("写到底应为 1，实际 %.2f", got)
	}
	if got := pageFill(-100); got != 0 {
		t.Fatalf("负坐标应夹到 0，实际 %.2f", got)
	}
}

func TestBetterLayoutPrefersFewerPages(t *testing.T) {
	a := RenderResult{Pages: 2, LastPageFill: 0.9}
	b := RenderResult{Pages: 3, LastPageFill: 0.95}
	if !betterLayout(a, b) {
		t.Fatal("页数少的应优先")
	}
	c := RenderResult{Pages: 3, LastPageFill: 0.5}
	d := RenderResult{Pages: 3, LastPageFill: 0.9}
	if !betterLayout(d, c) {
		t.Fatal("同页数时末页填充率高的应优先")
	}
}

// 回归：内容量变化时，最后页不能只剩一点内容（孤页）。
// 渲染器应自动压缩进上一页，或把末页撑到至少 40%。
func TestNoOrphanLastPageAcrossContentSizes(t *testing.T) {
	for n := 20; n <= 220; n += 20 {
		var b strings.Builder
		for i := 0; i < n; i++ {
			b.WriteString("这是一段用来占位的正文，模拟报告里的说明文字，长度大约两三行。")
		}
		doc := Document{
			Title:    "分页回归",
			Meta:     Meta{GeneratedAt: "2026-12-01T00:00:00Z", SnapshotAt: "2026-12-01"},
			Sections: []Section{{Key: "s", Heading: "正文", Lead: b.String()}},
		}
		res, err := Render(doc)
		if err != nil {
			t.Fatalf("n=%d 渲染失败：%v", n, err)
		}
		if res.Pages > 1 && res.LastPageFill < 0.40 {
			t.Fatalf("n=%d 出现孤页：pages=%d fill=%.2f", n, res.Pages, res.LastPageFill)
		}
	}
}

// 词云回归（issue #53）：一句话重复出现时，不得把它的重叠 6-gram 窗口
// 当成多个高频词（"为什么都在买/么都在买筋膜/人为什么都在…"）。
// 改为词典分词后，结果应是真正的词（年轻人/筋膜枪/北美/竞争），
// 而不是句子碎片。
func TestAnalyzeWordsDropsOverlappingGramWindows(t *testing.T) {
	texts := make([]string, 0, 8)
	for i := 0; i < 4; i++ {
		texts = append(texts, "年轻人为什么都在买筋膜枪", "北美市场带动，竞争太卷是买家讨论重点。")
	}
	insight := AnalyzeWords(texts, 8)
	got := map[string]bool{}
	for _, w := range insight.HotWords {
		got[w.Word] = true
	}
	for _, frag := range []string{
		"为什么都在买", "么都在买筋膜", "人为什么都在", "什么都在买筋",
		"争太卷是买家", "卷是买家讨论", "家讨论重点", "是买家讨论重",
		"年轻人为什么", "轻人为什么都", "北美市场带动", "买家讨论重点",
	} {
		if got[frag] {
			t.Fatalf("句子碎片不应入选：%q → %+v", frag, insight.HotWords)
		}
	}
	for _, want := range []string{"筋膜枪", "年轻人", "北美", "竞争"} {
		if !got[want] {
			t.Fatalf("分词级词条 %q 应入选：%+v", want, insight.HotWords)
		}
	}
}

// 词云回归：分词后不得再出现「线吸尘器」「吸尘器哪个」这种子串碎片。
func TestAnalyzeWordsRejectsSubstringFragments(t *testing.T) {
	texts := []string{
		"无线吸尘器和有线吸尘器，哪种更适合现代家庭使用？",
		"无线吸尘器真的比有线吸尘器好用吗？有哪些优缺点？",
		"国产吸尘器哪个品牌最能打？",
		"吸尘器有线的好还是无线的好?",
		"无线吸尘器应该怎样选购？",
	}
	insight := analyzeWords(texts, 8, "无线吸尘器")
	got := map[string]bool{}
	for _, w := range insight.HotWords {
		got[w.Word] = true
	}
	for _, frag := range []string{"线吸尘器", "吸尘器哪个", "无线吸尘器哪", "吸尘器有线"} {
		if got[frag] {
			t.Fatalf("子串碎片不应入选：%q → %+v", frag, insight.HotWords)
		}
	}
	if !got["无线吸尘器"] {
		t.Fatalf("品类名应完整保留：%+v", insight.HotWords)
	}
}

// 词云回归（issue #53）：句子内不得切出跨词窗口；否定/程度词不应被剥掉。
// 改为词典分词后，「用料对得起价格」这种整句片段会拆成 用料/对得起/价格，
// 痛点短语「高挡位噪音像电钻」仍作为整词保留。
func TestAnalyzeWordsKeepsPhraseBoundaries(t *testing.T) {
	texts := make([]string, 0, 4)
	for i := 0; i < 4; i++ {
		texts = append(texts, "第二台了，做工和用料对得起价格没让我失望，唯独高挡位噪音像电钻希望下一代改掉。")
	}
	insight := AnalyzeWords(texts, 8)
	got := map[string]bool{}
	for _, w := range insight.HotWords {
		got[w.Word] = true
	}
	for _, frag := range []string{"和用料对得起", "料对得起价格", "得起价格没", "工和用料对得", "我失望"} {
		if got[frag] {
			t.Fatalf("跨词窗口不应入选：%q → %+v", frag, insight.HotWords)
		}
	}
	for _, want := range []string{"做工", "用料", "价格", "高挡位噪音像电钻"} {
		if !got[want] {
			t.Fatalf("词条 %q 应入选：%+v", want, insight.HotWords)
		}
	}
}
