package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"

	"github.com/rf-us/zhihai-radar/internal/report"
	"github.com/rf-us/zhihai-radar/internal/store"
	"github.com/rf-us/zhihai-radar/internal/supply"
)

type replayDetail struct {
	Opportunity store.Opportunity `json:"opportunity"`
	Evidence    []store.Evidence  `json:"evidence"`
}

type replayCategory struct {
	Keyword string            `json:"keyword"`
	Detail  replayDetail      `json:"detail_after_cost"`
	Cost    *store.CostRecord `json:"cost"`
	Quotes  []supply.Quote    `json:"quotes"`
}

func main() {
	if err := generate(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func generate() error {
	input, err := os.ReadFile("demo/data/replay.json")
	if err != nil {
		return err
	}
	var replay struct {
		Categories []replayCategory `json:"categories"`
	}
	if err := json.Unmarshal(input, &replay); err != nil {
		return err
	}

	recorded := map[string]bool{"便携咖啡机": true, "折叠露营灯": true, "宠物饮水机": true}
	documents := make(map[string]report.Document, len(recorded))
	for _, entry := range replay.Categories {
		if !recorded[entry.Keyword] {
			continue
		}
		opportunity := entry.Detail.Opportunity
		if opportunity.ID <= 0 || entry.Cost == nil || entry.Cost.OpportunityID != opportunity.ID ||
			entry.Cost.CreatedAt.IsZero() || len(entry.Detail.Evidence) == 0 || len(entry.Quotes) == 0 {
			return fmt.Errorf("%s: 回放缺少报告所需的成本、证据或报价", entry.Keyword)
		}
		comparison, err := supply.Compare(entry.Quotes, 1000)
		if err != nil {
			return fmt.Errorf("%s: %w", entry.Keyword, err)
		}
		documents[strconv.FormatInt(opportunity.ID, 10)] = report.Assemble(report.AssembleInput{
			Opportunity: opportunity,
			Evidence:    entry.Detail.Evidence,
			Cost:        entry.Cost,
			Quotes:      entry.Quotes,
			Comparison:  comparison,
			Sections:    []string{"compliance", "logistics", "aftersales"},
			Now:         entry.Cost.CreatedAt,
		})
	}
	if len(documents) != len(recorded) {
		return fmt.Errorf("首发品类报告数量应为 %d，实际为 %d", len(recorded), len(documents))
	}
	encoded, err := json.MarshalIndent(documents, "", "  ")
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(append(encoded, '\n'))
	return err
}
