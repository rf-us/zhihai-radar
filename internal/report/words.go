package report

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// 文本洞察：从证据标题与摘要里提高频词、卖点词、痛点词。
//
// 高频词先分词再计数（见 segment.go）。分词词典以结巴词典为底，补了目录
// 品类、痛点短语、BOM 零件与电商属性词；品类名、卖点/痛点词典在运行时
// 作为高优先级补充词，保证「无线吸尘器」「清洗麻烦」不会被切碎。

var stopWords = map[string]bool{
	// 代词、指代、语气
	"我们": true, "你们": true, "他们": true, "她们": true, "它们": true,
	"自己": true, "大家": true, "别人": true, "这个": true, "那个": true,
	"这些": true, "那些": true, "这里": true, "那里": true, "这样": true,
	"那样": true, "什么": true, "怎么": true, "怎样": true, "如何": true,
	"哪些": true, "哪个": true, "哪种": true, "哪里": true, "为什么": true,
	"是否": true, "是不是": true, "有没有": true, "能不能": true,
	"可不可以": true, "值不值得": true, "值不值": true, "什么样": true,
	// 连词、介词、副词
	"就是": true, "但是": true, "而且": true, "因为": true, "所以": true,
	"如果": true, "虽然": true, "然而": true, "然后": true, "不过": true,
	"还是": true, "只是": true, "已经": true, "可以": true, "可能": true,
	"一定": true, "应该": true, "需要": true, "真的": true, "非常": true,
	"比较": true, "特别": true, "有点": true, "稍微": true, "完全": true,
	"确实": true, "其实": true, "当然": true, "总是": true, "经常": true,
	"一直": true, "最后": true, "日常": true, "目前": true, "现在": true,
	"以后": true, "以前": true, "之前": true, "之后": true, "开始": true,
	// 空泛名词/动词
	"东西": true, "问题": true, "情况": true, "方面": true, "地方": true,
	"方式": true, "方法": true, "效果": true, "优点": true, "缺点": true,
	"好处": true, "坏处": true, "原理": true, "结构": true, "作用": true,
	"时候": true, "使用": true, "用起来": true, "建议": true, "推荐": true,
	"讨论": true, "品牌": true, "产品": true, "用户": true, "买家": true,
	"卖家": true, "市场": true, "带动": true, "重点": true, "销量": true,
	"热销": true, "新宠": true, "赛道": true, "升温": true, "对比": true,
	"选择": true, "购买": true, "入手": true, "打算": true, "认为": true,
	"表示": true, "出现": true, "导致": true, "造成": true, "影响": true,
	"解决": true, "注意": true, "担心": true, "发现": true, "看到": true,
	"知道": true, "希望": true, "样子": true, "一款": true, "三款": true,
	"第一台": true, "第二台": true, "一点": true, "一次": true, "两天": true,
	"三个月": true, "两个月": true, "个月": true, "半年": true, "一年": true,
	"分钟": true, "小时": true,
	"过来人": true, "怎么样": true, "好不好": true, "唯独": true,
	"改掉": true, "下一代": true, "失望": true, "第二": true, "第三": true,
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
	return analyzeWords(texts, topN, "")
}

func analyzeWords(texts []string, topN int, keyword string) WordInsight {
	if topN <= 0 {
		topN = 8
	}
	keyword = strings.TrimSpace(keyword)

	// 本次分析的补充词典：品类名与人工整理的卖点/痛点整词优先。
	extra := make(map[string]int, len(sellingLexicon)+len(painLexicon)+8)
	for _, w := range sellingLexicon {
		extra[w] = 100000
	}
	for _, w := range painLexicon {
		extra[w] = 100000
	}
	if isCandidateWord(keyword) {
		extra[keyword] = 1000000
		// 品类名的后缀（无线吸尘器 → 吸尘器）如果本身是通用词，也允许独立成词。
		dict := loadWordDict()
		runes := []rune(keyword)
		for i := 1; i < len(runes)-1; i++ {
			suffix := string(runes[i:])
			if _, ok := dict[suffix]; ok {
				if extra[suffix] < 5000 {
					extra[suffix] = 5000
				}
			}
		}
	}

	tf := map[string]int{}
	df := map[string]int{}
	for _, text := range texts {
		seen := make(map[string]bool)
		for _, word := range segmentWords(text, extra, keyword) {
			if !isCandidateWord(word) || stopWords[word] {
				continue
			}
			tf[word]++
			if !seen[word] {
				df[word]++
				seen[word] = true
			}
		}
	}

	// 高频词候选：出现于至少 2 条文本的普通词；词典整词放宽到 1 次，
	// 因为「漏水」「售后」这类词出现一次也值得给读者看。
	lexicon := make(map[string]bool, len(sellingLexicon)+len(painLexicon))
	for _, w := range sellingLexicon {
		lexicon[w] = true
	}
	for _, w := range painLexicon {
		lexicon[w] = true
	}

	type cand struct {
		word  string
		count int
		docs  int
	}
	cands := make([]cand, 0, len(tf))
	for word, count := range tf {
		if word == keyword {
			continue
		}
		if df[word] < 2 && !lexicon[word] {
			continue
		}
		cands = append(cands, cand{word: word, count: count, docs: df[word]})
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].docs != cands[j].docs {
			return cands[i].docs > cands[j].docs
		}
		if cands[i].count != cands[j].count {
			return cands[i].count > cands[j].count
		}
		li, lj := utf8.RuneCountInString(cands[i].word), utf8.RuneCountInString(cands[j].word)
		if li != lj {
			return li > lj
		}
		return cands[i].word < cands[j].word
	})

	ranked := make([]WordCount, 0, topN)
	if keywordCount := tf[keyword]; keywordCount >= 2 {
		ranked = append(ranked, WordCount{Word: keyword, Count: keywordCount})
	}
	for _, c := range cands {
		if len(ranked) >= topN {
			break
		}
		ranked = append(ranked, WordCount{Word: c.word, Count: c.count})
	}

	low := strings.ToLower(strings.Join(texts, " "))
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
		HotWords:   ranked,
		Selling:    topCounts(selling, topN/2+1),
		PainPoints: topCounts(pain, topN/2+1),
	}
}

// isCandidateWord 只接受 2–12 个汉字：单字和 ASCII 片段不进词云。
func isCandidateWord(s string) bool {
	n := utf8.RuneCountInString(s)
	if n < 2 || n > maxWordLen {
		return false
	}
	for _, r := range s {
		if !unicode.Is(unicode.Han, r) {
			return false
		}
	}
	return true
}

func topCounts(m map[string]int, limit int) []WordCount {
	out := make([]WordCount, 0, len(m))
	for w, c := range m {
		if c > 0 {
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
