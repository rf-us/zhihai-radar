package report

// 中文断行：gopdf 的 MultiCell 按宽度硬断，会把「。」「，」等标点挤到行首，
// 中文排版里这是明确的错误（避头尾）。这里自己做断行，保证：
//   - 每行宽度不超过 maxWidth（用注入的字体测量，精确到字符）；
//   - 行首不出现禁止标点（必要时把上一行末字符一起移到下一行）；
//   - 保留原文的换行符。

// noLineStart 是不能出现在行首的字符（避头）。
var noLineStart = map[rune]bool{
	'。': true, '，': true, '、': true, '；': true, '：': true, '！': true, '？': true,
	'）': true, '》': true, '」': true, '』': true, '】': true, '〕': true, '〉': true,
	'”': true, '’': true, '…': true, '·': true, '%': true, '‰': true,
	'.': true, ',': true, '!': true, '?': true,
}

// WrapCJK 把一段文本按 maxWidth 断成多行。
// widthOf 注入字体测量（真实渲染用 gopdf.MeasureTextWidth），便于测试。
func WrapCJK(text string, maxWidth float64, widthOf func(string) float64) []string {
	if text == "" {
		return nil
	}
	if maxWidth <= 0 {
		return []string{text}
	}
	var lines []string
	for _, para := range splitKeepNewline(text) {
		if para == "\n" {
			lines = append(lines, "")
			continue
		}
		lines = append(lines, wrapParagraph(para, maxWidth, widthOf)...)
	}
	return lines
}

func splitKeepNewline(text string) []string {
	var out []string
	var cur []rune
	for _, r := range text {
		if r == '\n' {
			if len(cur) > 0 {
				out = append(out, string(cur))
				cur = nil
			}
			out = append(out, "\n")
			continue
		}
		cur = append(cur, r)
	}
	if len(cur) > 0 {
		out = append(out, string(cur))
	}
	return out
}

func wrapParagraph(text string, maxWidth float64, widthOf func(string) float64) []string {
	runes := []rune(text)
	var lines []string
	var line []rune
	flush := func() {
		lines = append(lines, string(line))
		line = nil
	}
	for _, r := range runes {
		// 用拼接字符串测宽，不要 append 到 line 上——append 可能复用底层数组，
		// 下面再 append 一次就会把同一个字符写两遍。
		candidate := string(line) + string(r)
		if len(line) > 0 && widthOf(candidate) > maxWidth {
			if r > ' ' && r <= '~' {
				start := len(line)
				for start > 0 && line[start-1] > ' ' && line[start-1] <= '~' {
					start--
				}
				if start > 0 && start < len(line) && widthOf(string(line[start:])+string(r)) <= maxWidth {
					token := append([]rune(nil), line[start:]...)
					line = line[:start]
					flush()
					line = append(token, r)
					continue
				}
			}
			// 当前字符是禁止行首标点：把上一行最后一个字符也移到下一行。
			if noLineStart[r] && len(line) > 1 {
				last := line[len(line)-1]
				line = line[:len(line)-1]
				flush()
				line = []rune{last, r}
				continue
			}
			flush()
			line = []rune{r}
			continue
		}
		line = append(line, r)
	}
	if len(line) > 0 {
		flush()
	}
	return lines
}
