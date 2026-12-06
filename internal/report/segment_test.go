package report

import (
	"encoding/json"
	"os"
	"testing"
)

// 词表随二进制嵌入，构建时漏了资源或 gzip 损坏都会让报告退化成没有高频词。
func TestWordDictLoads(t *testing.T) {
	dict := loadWordDict()
	if len(dict) < 10000 {
		t.Fatalf("词表条目过少：%d", len(dict))
	}
	for _, word := range []string{"无线吸尘器", "吸尘器", "咖啡机", "年轻人", "续航"} {
		if _, ok := dict[word]; !ok {
			t.Fatalf("词表缺少 %q", word)
		}
	}
}

// 目录新增品类时若忘了重跑 scripts/make_worddict.py，品类名会被切碎。
func TestWordDictCoversCatalogKeywords(t *testing.T) {
	raw, err := os.ReadFile("../../assets/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var catalog struct {
		Products []struct {
			Keyword string `json:"keyword"`
		} `json:"products"`
	}
	if err := json.Unmarshal(raw, &catalog); err != nil {
		t.Fatal(err)
	}
	dict := loadWordDict()
	for _, p := range catalog.Products {
		if _, ok := dict[p.Keyword]; !ok {
			t.Errorf("词表缺少品类名 %q，请重跑 scripts/make_worddict.py", p.Keyword)
		}
	}
}
