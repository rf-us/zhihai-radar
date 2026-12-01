package report

import (
	"strings"
	"testing"
)

// 假宽度：汉字 1 单位，ASCII 0.55 单位，乘以字号无关的常数。
func wrapFakeWidth(text string) float64 {
	var w float64
	for _, r := range text {
		if r < 0x80 {
			w += 0.55
		} else {
			w += 1
		}
	}
	return w * 10
}

// 回归：每行宽度不超过上限（真实 bug：MultiCell 硬断没有宽度保证，需自测）。
func TestWrapCJKRespectsWidth(t *testing.T) {
	text := strings.Repeat("这是一段用来测试中文断行的文字，包含标点。", 8)
	const maxW = 120.0
	lines := WrapCJK(text, maxW, wrapFakeWidth)
	if len(lines) < 2 {
		t.Fatalf("长文本应断成多行，实际 %d 行", len(lines))
	}
	for i, line := range lines {
		if w := wrapFakeWidth(line); w > maxW+0.001 {
			t.Fatalf("第 %d 行宽 %.1f 超过上限 %.1f：%q", i+1, w, maxW, line)
		}
	}
}

// 回归：行首不得出现禁止标点（真实 bug：句号被挤到下一行行首）。
func TestWrapCJKNoForbiddenLineStart(t *testing.T) {
	// 构造让标点恰好落在断行边界的文本。
	text := strings.Repeat("中文断行测试", 12) + "。"
	for _, maxW := range []float64{60, 70, 80, 90, 100, 110, 120} {
		lines := WrapCJK(text, maxW, wrapFakeWidth)
		for i, line := range lines {
			if line == "" {
				continue
			}
			first := []rune(line)[0]
			if noLineStart[first] {
				t.Fatalf("maxW=%.0f 第 %d 行以禁止标点 %q 开头：%q", maxW, i+1, first, line)
			}
		}
	}
}

// 回归：所有行拼回去应与原文一致（断行不能吞字或重复）。
func TestWrapCJKPreservesText(t *testing.T) {
	text := "焦糖拿铁咖啡机卖到北美，定价 $50，长期代工，想重点看认证和售后。"
	for _, maxW := range []float64{50, 80, 120, 200} {
		lines := WrapCJK(text, maxW, wrapFakeWidth)
		if got := strings.Join(lines, ""); got != text {
			t.Fatalf("maxW=%.0f 断行后文本不一致：\n got=%q\nwant=%q", maxW, got, text)
		}
	}
}

// 回归：换行符保留为独立空行。
func TestWrapCJKKeepsNewline(t *testing.T) {
	lines := WrapCJK("第一段\n第二段", 100, wrapFakeWidth)
	if len(lines) != 3 || lines[0] != "第一段" || lines[1] != "" || lines[2] != "第二段" {
		t.Fatalf("换行处理错误：%#v", lines)
	}
}
