// Command replaydoc 给静态回放数据补上网页报告文档。
//
// 静态站没有后端，决策页只能下载 PDF；把报告文档一并录进 replay.json 后，
// 静态站也能显示与真实服务相同的七章网页报告。
//
// 用法：
//
//	go run ./cmd/replaydoc -file demo/data/replay.json
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/rf-us/zhihai-radar/internal/report"
	"github.com/rf-us/zhihai-radar/internal/store"
	"github.com/rf-us/zhihai-radar/internal/supply"
)

type detail struct {
	Opportunity store.Opportunity `json:"opportunity"`
	Evidence    []store.Evidence  `json:"evidence"`
}

func main() {
	path := flag.String("file", "demo/data/replay.json", "replay.json 路径")
	flag.Parse()

	raw, err := os.ReadFile(*path)
	if err != nil {
		fail(err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		fail(err)
	}
	var categories []json.RawMessage
	if err := json.Unmarshal(top["categories"], &categories); err != nil {
		fail(err)
	}

	now := time.Now().UTC()
	if g, ok := top["generated_at"]; ok {
		var s string
		if json.Unmarshal(g, &s) == nil {
			if t, err := time.Parse(time.RFC3339, s); err == nil {
				now = t
			}
		}
	}

	for i, item := range categories {
		var category map[string]json.RawMessage
		if err := json.Unmarshal(item, &category); err != nil {
			fail(fmt.Errorf("category %d: %w", i, err))
		}
		key := "detail_after_cost"
		if _, ok := category[key]; !ok {
			key = "detail"
		}
		var d detail
		if err := json.Unmarshal(category[key], &d); err != nil {
			fail(fmt.Errorf("category %d detail: %w", i, err))
		}
		cost := decodeCost(category["cost"])
		quotes := decodeQuotes(category["quotes"])
		comparison := decodeComparison(category["compare"])
		var sections []string
		if d.Opportunity.Analysis != nil && d.Opportunity.Analysis.Plan != nil {
			sections = d.Opportunity.Analysis.Plan.Sections
		}
		doc := report.Assemble(report.AssembleInput{
			Opportunity: d.Opportunity,
			Evidence:    d.Evidence,
			Cost:        cost,
			Quotes:      quotes,
			Comparison:  comparison,
			Sections:    sections,
			Now:         now,
		})
		encoded, err := json.Marshal(doc)
		if err != nil {
			fail(fmt.Errorf("category %d marshal: %w", i, err))
		}
		category["report_document"] = encoded
		categories[i], err = json.Marshal(category)
		if err != nil {
			fail(fmt.Errorf("category %d encode: %w", i, err))
		}
	}

	top["categories"], _ = json.Marshal(categories)
	out, err := json.Marshal(top)
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(*path, out, 0o644); err != nil {
		fail(err)
	}
	fmt.Printf("已写入 %d 个品类的网页报告：%s（%.1f MB）\n", len(categories), *path, float64(len(out))/1024/1024)
}

func decodeCost(raw json.RawMessage) *store.CostRecord {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var v store.CostRecord
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	return &v
}

func decodeQuotes(raw json.RawMessage) []supply.Quote {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var v []supply.Quote
	_ = json.Unmarshal(raw, &v)
	return v
}

func decodeComparison(raw json.RawMessage) []supply.Comparison {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var v []supply.Comparison
	_ = json.Unmarshal(raw, &v)
	return v
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
