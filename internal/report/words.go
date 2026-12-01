package report

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// 文本洞察：从证据标题与摘要里提高频词、卖点词、痛点词。
// 不引入分词库：中文按 2–3 gram 切分并过滤停用词/数字，
// 足够在报告里给出「用户反复在说什么」的可解释线索，且不编造语料。

var stopWords = map[string]bool{
	"就是": true, "但是": true, "可以": true, "这个": true, "那个": true,
	"一个": true, "没有": true, "还是": true, "自己": true, "大家": true,
	"觉得": true, "感觉": true, "真的": true, "非常": true, "比较": true,
	"已经": true, "不过": true, "所以": true, "因为": true, "如果": true,
	"什么": true, "怎么": true, "这样": true, "那样": true, "一下": true,
	"现在": true, "之后": true, "开始": true, "可能": true, "一定": true,
	"使用": true, "用起来": true,
	"个月": true, "三个月": true, "两个月": true,
	"半年": true, "一年": true, "之前": true,
	"时候": true, "东西": true,
}

var sellingLexicon = []string{
	"便携", "轻便", "好清洗", "易清洗", "好用的", "实用", "性价比", "便宜",
	"耐用", "保温", "快速", "方便", "小巧", "稳定", "推荐", "质感",
}

var painLexicon = []string{
	"难清洗", "清洗麻烦", "难拆", "漏水", "故障", "太重", "偏大", "噪音",
	"不耐用", "烫手", "异味", "退货", "售后", "充不进", "坏了", "不稳定",
}

// AnalyzeWords 汇总证据文本，返回高频词/卖点词/痛点词（各最多 topN）。
func AnalyzeWords(texts []string, topN int) WordInsight {
	if topN <= 0 {
		topN = 8
	}
	all := strings.Join(texts, " ")
	low := strings.ToLower(all)

	freq := map[string]int{}
	trim := map[string]int{} // 词典词命中，优先作为完整词
	// 中文 2–6 gram：产品名常达五字（便携咖啡机/宠物饮水机），
	// 上限取到 6 才能让完整品名入选；更长的组合由去重兜底。
	runes := []rune(all)
	for n := 2; n <= 6; n++ {
		for i := 0; i+n <= len(runes); i++ {
			gram := string(runes[i : i+n])
			if !isChineseWord(gram) || stopWords[gram] {
				continue
			}
			freq[gram]++
		}
	}
	// 词典词是人工整理的完整词，直接入选并去掉其所有子串。
	for _, dict := range [][]string{sellingLexicon, painLexicon} {
		for _, w := range dict {
			if utf8.RuneCountInString(w) >= 2 && strings.Contains(low, strings.ToLower(w)) {
				trim[w]++
			}
		}
	}
	for w, c := range trim {
		freq[w] += c
	}
	// 去掉被更长高频词包含、且几乎没有独立出现的短词（长词碎片）。
	// 例："便携咖啡机"出现 6 次时，"携咖啡"作为其子串也恰好出现 6 次、
	// 独立 0 次，是切分碎片；而"咖啡机"若另有独立提及（7 次 > 6 次）
	// 则保留。独立次数按 频次差 长词频次 估算，阈值 2 与入选门槛一致。
	// 两条豁免：跨词边界的低证据长词（频次 1 且非词典词）没有删除权，
	// 否则会反杀真词；词典整词是人工整理的，不作为碎片删除。
	words := make([]string, 0, len(freq))
	for w := range freq {
		words = append(words, w)
	}
	sort.Slice(words, func(i, j int) bool { return utf8.RuneCountInString(words[i]) > utf8.RuneCountInString(words[j]) })
	for _, long := range words {
		lc := utf8.RuneCountInString(long)
		if freq[long] < 2 && trim[long] == 0 {
			continue
		}
		for _, short := range words {
			if utf8.RuneCountInString(short) >= lc {
				continue
			}
			if trim[short] > 0 {
				continue
			}
			if !strings.Contains(long, short) {
				continue
			}
			if freq[short]-freq[long] < 2 {
				delete(freq, short)
			}
		}
	}
	// 词典词命中：卖点/痛点按整词计数，作为更强的信号。
	selling, pain := map[string]int{}, map[string]int{}
	for _, w := range sellingLexicon {
		if c := strings.Count(low, strings.ToLower(w)); c > 0 {
			selling[w] += c
		}
	}
	for _, w := range painLexicon {
		if c := strings.Count(low, strings.ToLower(w)); c > 0 {
			pain[w] += c
		}
	}

	return WordInsight{
		HotWords:   topWords(freq, topN, trim),
		Selling:    topWords(selling, topN/2+1, trim),
		PainPoints: topWords(pain, topN/2+1, trim),
	}
}

// isChineseWord 只保留全汉字片段，跳过空格、数字、标点与ASCII。

func isChineseWord(s string) bool {
	for _, r := range s {
		if !unicode.Is(unicode.Han, r) {
			return false
		}
	}
	return true
}

func topWords(m map[string]int, limit int, trim map[string]int) []WordCount {
	out := make([]WordCount, 0, len(m))
	for w, c := range m {
		// 单次出现基本是跨词边界的噪声切片，只有词典整词（人工整理）
		// 出现一次也承认；普通 gram 需出现至少 2 次。
		if c >= 2 || trim[w] > 0 {
			out = append(out, WordCount{Word: w, Count: c})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Word < out[j].Word
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}
