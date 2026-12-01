package report

import (
	"strings"
	"testing"
	"time"

	"github.com/rf-us/zhihai-radar/internal/dialogue"
	"github.com/rf-us/zhihai-radar/internal/domain"
	"github.com/rf-us/zhihai-radar/internal/store"
)

func TestAssembleFixedAndConditionalSections(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	opp := store.Opportunity{
		Keyword: "便携咖啡机", Name: "便携咖啡机", Category: "家居小家电",
		Scores:  domain.Scores{Demand: 80, Pain: 70, Trend: 60, Competition: 30, Confidence: 0.8},
		Verdict: "需进一步验证", Reasons: []string{"D5 未测算：综合分只覆盖 0.80 的权重"},
		CreatedAt: now,
		Analysis:  &store.AnalysisContext{Mode: "fixture", Plan: &dialogue.Plan{Market: "na"}},
	}
	doc := Assemble(AssembleInput{Opportunity: opp, Now: now.AddDate(0, 0, 1)})
	if doc.Meta.Market != "北美" || doc.Meta.Source != "离线快照" || doc.Meta.SnapshotAt != "2026-11-27" {
		t.Fatalf("报告应保留对话市场与本次分析的数据批次：%+v", doc.Meta)
	}
	// 固定章节：结论 / 需求 / 文本洞察 / 竞争 / 成本 / 供应链 / 风险，共 7 节。
	if len(doc.Sections) != 7 {
		t.Fatalf("无条件章节应为 7 节，got %d", len(doc.Sections))
	}
	if doc.Sections[2].Key != "words" {
		t.Fatalf("应含文本洞察章节：%+v", doc.Sections[2].Key)
	}
	// 无成本时必须明说没做测算，不能编 0。
	costSection := doc.Sections[4]
	if !strings.Contains(costSection.Lead, "成本测算") {
		t.Fatalf("缺成本应说明未测算：%s", costSection.Lead)
	}
	if strings.Contains(costSection.Lead, "¥0.00") {
		t.Fatalf("缺成本不应编出 0 元金额：%s", costSection.Lead)
	}

	withCond := Assemble(AssembleInput{Opportunity: opp, Now: now, Sections: []string{"compliance", "logistics"}})
	if len(withCond.Sections) != 9 {
		t.Fatalf("两个条件章节应为 9 节，got %d", len(withCond.Sections))
	}
	if withCond.Sections[7].Key != "compliance" || withCond.Sections[8].Key != "logistics" {
		t.Fatalf("条件章节顺序错误：%+v", withCond.Sections[7:])
	}
	if !strings.Contains(withCond.Sections[7].Lead, "认证门槛") {
		t.Fatalf("条件章节应写明触发理由：%s", withCond.Sections[7].Lead)
	}
}

func TestAssembleEvidenceIsTraceable(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	pub := now.AddDate(0, 0, -5)
	opp := store.Opportunity{Keyword: "x", Name: "x", CreatedAt: now,
		Scores: domain.Scores{Demand: 80, Confidence: 0.8}}
	doc := Assemble(AssembleInput{
		Opportunity: opp, Now: now,
		Evidence: []store.Evidence{{
			Source: "zhihu_search", Title: "真实体验", URL: "https://www.zhihu.com/q/1",
			Snippet: "清洗麻烦", PublishedAt: &pub,
		}},
	})
	if len(doc.Sections[1].Evidence) != 1 {
		t.Fatal("应带一条证据")
	}
	ev := doc.Sections[1].Evidence[0]
	if ev.URL != "https://www.zhihu.com/q/1" || ev.CollectedAt != "2026-11-22" {
		t.Fatalf("证据不可回溯：%+v", ev)
	}
}

func TestAssembleIsDeterministic(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	opp := store.Opportunity{Keyword: "x", Name: "x", CreatedAt: now,
		Scores: domain.Scores{Demand: 80, Confidence: 0.8}}
	a := Assemble(AssembleInput{Opportunity: opp, Now: now})
	b := Assemble(AssembleInput{Opportunity: opp, Now: now})
	if a.Meta.GeneratedAt != b.Meta.GeneratedAt {
		t.Fatal("注入同一时间应生成同一时间戳")
	}
}
