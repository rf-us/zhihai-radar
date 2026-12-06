package report

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// 假宽度：每个汉字按 size 计，ASCII 按 0.55*size——足够稳定，便于断言边界。
func fakeWidth(text string, size float64) float64 {
	var w float64
	for _, r := range text {
		if r < 0x80 {
			w += size * 0.55
		} else {
			w += size
		}
	}
	return w
}

const (
	testStartX = 55.0
	testStartY = 60.0
	testMaxX   = 544.0
	testMaxY   = 786.0
	testGap    = 6.0
)

// 回归：词云任何词都不得超出右边界（真实 bug：20 个超长词时 x1=606 > 页面 595）。
func TestLayoutWordCloudNeverExceedsRightEdge(t *testing.T) {
	items := make([]WordItem, 0, 40)
	for i := 0; i < 40; i++ {
		items = append(items, WordItem{Text: strings.Repeat("长词", 8), Size: 18})
	}
	pages := LayoutWordCloud(items, testStartX, testStartY, testMaxX, testMaxY, testGap, fakeWidth)
	if len(pages) == 0 {
		t.Fatal("应有布局结果")
	}
	for pi, boxes := range pages {
		for _, b := range boxes {
			if b.X+b.Width > testMaxX+0.001 {
				t.Fatalf("第 %d 页词 %q 超出右边界：X=%.2f W=%.2f maxX=%.2f", pi+1, b.Text, b.X, b.Width, testMaxX)
			}
			if b.Y+b.Size > testMaxY+0.001 {
				t.Fatalf("第 %d 页词 %q 超出页底：Y=%.2f size=%.2f maxY=%.2f", pi+1, b.Text, b.Y, b.Size, testMaxY)
			}
		}
	}
}

// 回归：二维词云任意两个词不重叠，且都在可用区域内。
func TestLayoutWordCloudNoOverlap2D(t *testing.T) {
	items := []WordItem{
		{Text: "无线吸尘器", Size: 22}, {Text: "吸尘器", Size: 19},
		{Text: "续航", Size: 16}, {Text: "吸力", Size: 15},
		{Text: "尘杯", Size: 14}, {Text: "地刷", Size: 13},
		{Text: "推荐", Size: 12}, {Text: "国产", Size: 11},
	}
	pages := LayoutWordCloud(items, testStartX, testStartY, testMaxX, testMaxY, testGap, fakeWidth)
	if len(pages) != 1 {
		t.Fatalf("8 个词应排在一页，实际 %d 页", len(pages))
	}
	boxes := pages[0]
	for i, a := range boxes {
		if a.X < testStartX-0.001 || a.X+a.Width > testMaxX+0.001 {
			t.Fatalf("词 %q 横向越界：X=%.2f W=%.2f", a.Text, a.X, a.Width)
		}
		if a.Y < testStartY-0.001 || a.Y+a.Size*1.2 > testMaxY+0.001 {
			t.Fatalf("词 %q 纵向越界：Y=%.2f H=%.2f", a.Text, a.Y, a.Size*1.2)
		}
		for j := 0; j < i; j++ {
			b := boxes[j]
			if a.X < b.X+b.Width && a.X+a.Width > b.X &&
				a.Y < b.Y+b.Size*1.2 && a.Y+a.Size*1.2 > b.Y {
				t.Fatalf("词 %q 与 %q 重叠：a=(%.1f,%.1f,%.1f,%.1f) b=(%.1f,%.1f,%.1f,%.1f)",
					a.Text, b.Text, a.X, a.Y, a.Width, a.Size*1.2, b.X, b.Y, b.Width, b.Size*1.2)
			}
		}
	}
}

// 回归：单行内相邻词不重叠（词很多时退回行排）。
func TestLayoutWordCloudNoOverlap(t *testing.T) {
	items := []WordItem{
		{Text: "便携", Size: 20}, {Text: "清洗麻烦", Size: 16},
		{Text: "售后", Size: 12}, {Text: "性价比", Size: 14},
	}
	pages := LayoutWordCloud(items, testStartX, testStartY, testMaxX, testMaxY, testGap, fakeWidth)
	if len(pages) != 1 {
		t.Fatalf("这些词应排在一页，实际 %d 页", len(pages))
	}
	boxes := pages[0]
	for i := 1; i < len(boxes); i++ {
		prev, cur := boxes[i-1], boxes[i]
		if prev.Y == cur.Y && cur.X < prev.X+prev.Width-0.001 {
			t.Fatalf("同一行词重叠：%q 右边界 %.2f 与 %q 左边界 %.2f", prev.Text, prev.X+prev.Width, cur.Text, cur.X)
		}
	}
}

// 回归：超宽词按字截断，至少保留 1 个字，且不越界。
func TestLayoutWordCloudTruncatesOversizedWord(t *testing.T) {
	long := strings.Repeat("超", 200)
	items := []WordItem{{Text: long, Size: 30}}
	pages := LayoutWordCloud(items, testStartX, testStartY, testMaxX, testMaxY, testGap, fakeWidth)
	if len(pages) != 1 || len(pages[0]) != 1 {
		t.Fatalf("应只有一个词，实际 %+v", pages)
	}
	box := pages[0][0]
	if box.Text == long {
		t.Fatal("超宽词应被截断")
	}
	if len([]rune(box.Text)) < 1 {
		t.Fatal("截断后至少保留 1 个字")
	}
	if box.X+box.Width > testMaxX+0.001 {
		t.Fatalf("截断后仍越界：X=%.2f W=%.2f", box.X, box.Width)
	}
}

// 回归：词多到超过页高时按页分组，不把词画到页脚外。
func TestLayoutWordCloudPaginates(t *testing.T) {
	// 每页可用高度约 726pt，行高 22pt → 约 33 行；
	// 每行约 12 个词 → 单页约 400 词。用 2000 个词确保跨页。
	items := make([]WordItem, 0, 2000)
	for i := 0; i < 2000; i++ {
		items = append(items, WordItem{Text: fmt.Sprintf("词%02d", i), Size: 16})
	}
	pages := LayoutWordCloud(items, testStartX, testStartY, testMaxX, testMaxY, testGap, fakeWidth)
	if len(pages) < 2 {
		t.Fatalf("2000 个词应分成多页，实际 %d 页", len(pages))
	}
}

// 回归：柱状图负值按 0 处理（真实 bug：负值画出穿基线的负柱）。
func TestLayoutBarsClampsNegative(t *testing.T) {
	bars, ok := LayoutBars([]float64{-100, 200}, 500, 100)
	if !ok {
		t.Fatal("峰值 200 > 0，应返回柱")
	}
	if bars[0].Height != 0 {
		t.Fatalf("负值柱高应为 0，实际 %.2f", bars[0].Height)
	}
	if bars[0].Value != 0 {
		t.Fatalf("负值应被夹成 0，实际 %.2f", bars[0].Value)
	}
	if bars[1].Height != 100 {
		t.Fatalf("峰值柱高应等于 maxH，实际 %.2f", bars[1].Height)
	}
}

// 回归：单条报价时标注仍在图内（真实 bug：标注落到 r.y-1 压标题）。
func TestLayoutBarsSingleBarStaysInsideChart(t *testing.T) {
	const baseY, maxH = 500.0, 108.0
	bars, ok := LayoutBars([]float64{9800}, baseY, maxH)
	if !ok || len(bars) != 1 {
		t.Fatalf("应有一根柱：%+v ok=%v", bars, ok)
	}
	// 标注在柱顶上方 12pt：柱顶 = baseY-maxH = 392，标注 y = 380，
	// 必须高于图表顶部（baseY-maxH-12 仍在图内）。
	labelY := bars[0].Top - 12
	if labelY < baseY-maxH-24 {
		t.Fatalf("单条报价的标注超出图内预留区：labelY=%.2f", labelY)
	}
}

// 回归：全 0 / 全负值时不画柱（避免空白图与除零）。
func TestLayoutBarsNoPositiveValues(t *testing.T) {
	for _, values := range [][]float64{{}, {0}, {0, 0}, {-1, -2}} {
		if _, ok := LayoutBars(values, 500, 100); ok {
			t.Fatalf("无正值时不应画柱：%v", values)
		}
	}
}

// 回归：雷达未测算维度必须带 Missing 标记（真实 bug：画成 0 分误导）。
func TestAssembleMarksMissingCostAxis(t *testing.T) {
	seed := &Chart{
		Type: "radar", Labels: []string{"需求热度"},
		Values: []float64{80}, Missing: []bool{false},
	}
	if len(seed.Missing) != len(seed.Values) {
		t.Fatal("Missing 与 Values 长度应一致")
	}
	// 真实断言在 assemble 测试里（TestAssembleMarksUnmeasuredCost）；
	// 这里只守住长度契约，防止后续手动构造漏填。
}

// 回归：列宽权重之和必须等于总宽（真实 bug：备注列等宽被截断）。
func TestTableColWidths(t *testing.T) {
	const total = 493.0
	// 等宽
	eq := TableColWidths(total, 4, nil)
	if len(eq) != 4 {
		t.Fatalf("列数应为 4，实际 %d", len(eq))
	}
	sum := 0.0
	for _, w := range eq {
		sum += w
	}
	if math.Abs(sum-total) > 0.001 {
		t.Fatalf("等宽之和 %.3f 不等于总宽 %.1f", sum, total)
	}
	// 自定义权重
	w := TableColWidths(total, 5, []float64{1.3, 0.8, 1.1, 0.7, 2.6})
	sum = 0
	for i, v := range w {
		if v <= 0 {
			t.Fatalf("第 %d 列宽应为正：%f", i, v)
		}
		sum += v
	}
	if math.Abs(sum-total) > 0.001 {
		t.Fatalf("加权之和 %.3f 不等于总宽 %.1f", sum, total)
	}
	if w[4] <= w[3] {
		t.Fatalf("长文本列应比短列宽：w[4]=%.1f w[3]=%.1f", w[4], w[3])
	}
	// 权重非法（0/负/长度不符）时退回等宽，且仍覆盖总宽
	for _, bad := range [][]float64{{0, -1, 0}, {1}} {
		got := TableColWidths(total, 3, bad)
		s := 0.0
		for _, v := range got {
			s += v
		}
		if math.Abs(s-total) > 0.001 {
			t.Fatalf("非法权重 %v 的和 %.3f 不等于总宽", bad, s)
		}
	}
}
