package report

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// 文本洞察：从证据标题与摘要里提高频词、卖点词、痛点词。
// 不引入分词库：从中文重复串中切分短语并过滤停用词，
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
//
// 高频词不用"2–6 gram 硬切 + 频次差去碎片"（旧实现）：那会把一句话切成
// 多个同频重叠窗口（「做工和用料对/和用料对得起/…」），也会漏掉同为 6 字
// 的互相重叠变体。现在改为**极大重复串 + 短语切分**：
//  1. 统计 2–maxPhraseGram 的所有子串频次；
//  2. 若一个串向左或向右扩展后频次不变，它只是更长重复串的切片，丢弃；
//  3. 剩下的极大重复串按标点/停用词/虚词切成短语，过长的句子自然被切开；
//  4. 子串有足够独立出现次数才保留。
func AnalyzeWords(texts []string, topN int) WordInsight {
	return analyzeWords(texts, topN, "")
}

func analyzeWords(texts []string, topN int, keyword string) WordInsight {
	if topN <= 0 {
		topN = 8
	}
	all := strings.Join(texts, " ")
	low := strings.ToLower(all)

	freq := countGramFreq(all)
	// 词典词是人工整理的完整词：直接承认（即使只出现一次），并去掉其子串。
	trim := map[string]int{}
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
	nonMaximal := nonMaximalRepeats(freq)

	hot := map[string]int{}
	for w, c := range freq {
		if c < 2 && trim[w] == 0 {
			continue // 单次出现多是跨词噪声，词典整词例外
		}
		if nonMaximal[w] {
			continue
		}
		for _, phrase := range splitPhrases(w) {
			if utf8.RuneCountInString(phrase) < 2 || stopWords[phrase] {
				continue
			}
			if hot[phrase] < c {
				hot[phrase] = c
			}
		}
	}
	keyword = strings.TrimSpace(keyword)
	keywordCount := freq[keyword] - trim[keyword]
	hasKeyword := keywordCount >= 2
	if hasKeyword {
		hot[keyword] = keywordCount
		for word := range hot {
			if word != keyword && strings.Contains(keyword, word) &&
				freq[word]-trim[word]-keywordCount*strings.Count(keyword, word) < 2 {
				delete(hot, word)
			}
		}
	}
	dropFragments(hot)
	var ranked []WordCount
	if hasKeyword {
		delete(hot, keyword)
		ranked = append([]WordCount{{Word: keyword, Count: keywordCount}}, topWords(hot, topN-1, trim)...)
	} else {
		ranked = topWords(hot, topN, trim)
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
		HotWords:   ranked,
		Selling:    topWords(selling, topN/2+1, trim),
		PainPoints: topWords(pain, topN/2+1, trim),
	}
}

const maxPhraseGram = 60 // 重复串上限：覆盖整条标题/短句，再由短语切分收敛

// countGramFreq 统计所有 2..maxPhraseGram 字的子串出现次数。
//
// 语料是证据标题与摘要（每篇报告十几条、每条一两百字），平方级枚举
// （每条文本 O(L×maxPhraseGram)）完全够用，不需要后缀自动机。
func countGramFreq(text string) map[string]int {
	freq := map[string]int{}
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		for n := 2; n <= maxPhraseGram && i+n <= len(runes); n++ {
			gram := string(runes[i : i+n])
			if !isChineseWord(gram) {
				break // 含标点/数字/ASCII：从这里开始的更长串也不合规
			}
			freq[gram]++
		}
	}
	return freq
}

func nonMaximalRepeats(freq map[string]int) map[string]bool {
	nonMaximal := make(map[string]bool)
	for extension, count := range freq {
		if count < 2 {
			continue
		}
		_, firstSize := utf8.DecodeRuneInString(extension)
		_, lastSize := utf8.DecodeLastRuneInString(extension)
		for _, shorter := range [...]string{extension[firstSize:], extension[:len(extension)-lastSize]} {
			if freq[shorter] == count {
				nonMaximal[shorter] = true
			}
		}
	}
	return nonMaximal
}

// phraseBreakers 是短语切分点：停用词与常见虚词/口语连接词。
// 只用于把"极大重复串"切成可展示的词条，不影响卖点/痛点词典。
var phraseBreakers = []string{
	"为什么", "都在", "这是", "就是", "但是", "而且", "因为", "所以", "如果",
	"已经", "可以", "没有", "还是", "自己", "大家", "觉得", "感觉", "真的",
	"非常", "比较", "不过", "什么", "怎么", "这样", "那样", "一下", "现在",
	"之后", "开始", "可能", "一定",
	// 只切"词汇边界"性质的虚词；否定词（不/没）、程度副词（很/太）、
	// 「对」不切——否则「不耐用」变「耐用」、「对得起」被拆成「得起」。
	"是", "的", "了", "和", "与", "在", "都", "也", "就",
	"把", "被", "让", "给", "而", "但", "并", "或", "等", "们",
	"吗", "呢", "吧", "啊", "这", "那", "有", "我", "你", "他", "它",
	"要", "会", "能", "可", "想", "说", "看",
}

// leadingVerbs 是句首常见的单字动词：切分后若残留在词头，去掉。
var leadingVerbs = []rune{'买', '卖', '看', '说', '选', '想', '要'}

// keepPrefixes 是本身就以单字动词开头的常用词，前缀不能当动词剥掉。
var keepPrefixes = []string{"买家", "卖家", "买手", "买入", "卖出", "看法", "说法", "用法", "做法", "想法"}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// maxPhraseLen 是词条最大长度：超过 8 个字的段落更像句子，不进词云。
const maxPhraseLen = 8

// edgeJunk 是词条首尾常见的虚词/代词/语气词：切段后从两端反复剥掉。
var edgeJunk = []rune{'的', '了', '是', '和', '与', '在', '都', '也', '就', '把', '被',
	'让', '给', '对', '而', '但', '并', '或', '等', '们', '吗', '呢', '吧', '啊',
	'我', '你', '他', '她', '它', '这', '那', '有', '没', '不', '很', '太', '又',
	'要', '会', '能', '可', '想', '说', '看'}

// trimEdgeChars 反复剥掉词条两端的虚词，直到两端都是实词字。
func trimEdgeChars(s string) string {
	runes := []rune(s)
	for len(runes) > 0 && containsRune(edgeJunk, runes[0]) {
		runes = runes[1:]
	}
	for len(runes) > 0 && containsRune(edgeJunk, runes[len(runes)-1]) {
		runes = runes[:len(runes)-1]
	}
	return string(runes)
}

// splitPhrases 把一个重复串切成短语：先按标点断句，再按停用词/虚词切段，
// 去掉句首单字动词与句尾语气词。
func splitPhrases(s string) []string {
	// 标点与空白一律当分隔符
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.Is(unicode.Han, r)
	})
	out := make([]string, 0, len(parts)*2)
	for _, part := range parts {
		rest := part
		for _, breaker := range phraseBreakers {
			rest = strings.ReplaceAll(rest, breaker, "|")
		}
		for _, seg := range strings.Split(rest, "|") {
			seg = strings.TrimSpace(seg)
			runes := []rune(seg)
			// 去掉句首单字动词（"买筋膜枪" → "筋膜枪"），但「买家/卖家」
			// 这类词本身就带这个字，不能拆。
			if len(runes) >= 3 && containsRune(leadingVerbs, runes[0]) &&
				!containsString(keepPrefixes, string(runes[:2])) {
				runes = runes[1:]
				seg = string(runes)
			}
			seg = trimEdgeChars(seg)
			if n := utf8.RuneCountInString(seg); n >= 2 && n <= maxPhraseLen {
				out = append(out, seg)
			}
		}
	}
	return out
}

func containsRune(rs []rune, r rune) bool {
	for _, x := range rs {
		if x == r {
			return true
		}
	}
	return false
}

// dropFragments 对互为子串的词去碎片：短词只有在"独立出现次数
// 明显更高"（差 ≥ 2）时才保留——否则它就是长词的切片。
func dropFragments(m map[string]int) {
	words := make([]string, 0, len(m))
	for w := range m {
		words = append(words, w)
	}
	sort.Slice(words, func(i, j int) bool {
		return utf8.RuneCountInString(words[i]) > utf8.RuneCountInString(words[j])
	})
	for _, long := range words {
		lc := utf8.RuneCountInString(long)
		for _, short := range words {
			if utf8.RuneCountInString(short) >= lc {
				continue
			}
			if !strings.Contains(long, short) {
				continue
			}
			if m[short]-m[long] < 2 {
				delete(m, short)
			}
		}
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
