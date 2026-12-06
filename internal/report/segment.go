package report

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"math"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

// 中文分词：报告里的高频词必须先是"词"，再谈频次。
//
// 旧实现从重复子串里硬切 2–8 字窗口，遇到「年轻人为什么都在买筋膜枪」这种
// 重复句，会同时产出「为什么都在买 / 人为什么都在 / 年轻人为什么」等互相
// 重叠的切片；遇到「无线吸尘器」又会产出「线吸尘器 / 吸尘器哪个」。
// 这些都不是用户会说的词，放在词云里只会让人读成两句被拆碎的话。
//
// 这里改为词典 + 动态规划分词：词表随二进制嵌入（见 scripts/make_worddict.py），
// 运行时不需要 Python，也不引入 CGO。词表以结巴词典为底，补了目录品类、
// 痛点短语、BOM 零件与电商属性词。

//go:embed assets/words.txt.gz
var wordDictGzip []byte

const (
	maxWordLen   = 12
	tokenPenalty = 12.0
)

var (
	wordDictOnce sync.Once
	wordDict     map[string]int
)

func loadWordDict() map[string]int {
	wordDictOnce.Do(func() {
		wordDict = make(map[string]int, 100000)
		zr, err := gzip.NewReader(bytes.NewReader(wordDictGzip))
		if err != nil {
			return
		}
		defer zr.Close()
		sc := bufio.NewScanner(zr)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) != 2 {
				continue
			}
			freq, err := strconv.Atoi(fields[1])
			if err != nil || freq <= 0 {
				continue
			}
			wordDict[fields[0]] = freq
		}
	})
	return wordDict
}

// segmentWords 把一段文本切成词。只处理连续汉字段；标点、数字、空白直接跳过。
// extra 是本次分析的补充词典（品类名、卖点/痛点词典），优先级高于通用词表。
// keyword 会先在文本里按整词切出来，保证「便携咖啡机」不会被拆成
// 「便携 / 咖啡 / 机」——品类名是报告的主语，必须完整出现。
//
// 用动态规划求总得分最高的切分，而不是贪心最长匹配：
// 贪心会把「研究生命起源」切成「研究生/命/起源」，DP 会选「研究/生命/起源」。
func segmentWords(text string, extra map[string]int, keyword string) []string {
	if keyword != "" && strings.Contains(text, keyword) {
		out := make([]string, 0, 16)
		for {
			i := strings.Index(text, keyword)
			if i < 0 {
				out = append(out, segmentWords(text, extra, "")...)
				return out
			}
			out = append(out, segmentWords(text[:i], extra, "")...)
			out = append(out, keyword)
			text = text[i+len(keyword):]
		}
	}
	dict := loadWordDict()
	runes := []rune(text)
	out := make([]string, 0, len(runes)/2)
	for i := 0; i < len(runes); {
		if !isHanRune(runes[i]) {
			i++
			continue
		}
		j := i
		for j < len(runes) && isHanRune(runes[j]) {
			j++
		}
		out = append(out, segmentRun(string(runes[i:j]), dict, extra)...)
		i = j
	}
	return out
}

func isHanRune(r rune) bool {
	return unicode.Is(unicode.Han, r)
}

func segmentRun(run string, dict, extra map[string]int) []string {
	runes := []rune(run)
	n := len(runes)
	if n == 0 {
		return nil
	}
	type choice struct {
		score float64
		size  int
		word  string
	}
	best := make([]choice, n+1)
	for i := n - 1; i >= 0; i-- {
		// 单字兜底：词表里没有的词，宁可切开也不把整句当一个词。
		best[i] = choice{score: -8 - tokenPenalty + best[i+1].score, size: 1, word: string(runes[i])}
		limit := n - i
		if limit > maxWordLen {
			limit = maxWordLen
		}
		for size := 2; size <= limit; size++ {
			word := string(runes[i : i+size])
			freq, ok := lookupWord(word, dict, extra)
			if !ok {
				continue
			}
			// 词长奖励让完整词（年轻人）压过等频的碎片组合（年轻+人为）；
			// tokenPenalty 抑制无意义的碎切，否则多切几刀总能靠词频和取胜。
			score := math.Log(float64(freq)+1) + 0.3*float64(size) - tokenPenalty + best[i+size].score
			if score > best[i].score {
				best[i] = choice{score: score, size: size, word: word}
			}
		}
	}
	out := make([]string, 0, n/2)
	for i := 0; i < n; i += best[i].size {
		out = append(out, best[i].word)
	}
	return out
}

func lookupWord(word string, dict, extra map[string]int) (int, bool) {
	if extra != nil {
		if freq, ok := extra[word]; ok {
			return freq, true
		}
	}
	freq, ok := dict[word]
	return freq, ok
}
