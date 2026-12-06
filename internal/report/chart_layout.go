package report

import (
	"math"
	"sort"
	"unicode/utf8"
)

// 图表布局的纯函数：只算坐标，不碰 PDF。
//
// 抽出来的原因：词云溢出页边、柱状图标注压标题这两个 bug 都是坐标计算错误，
// 只能在画出来之后靠肉眼发现。把布局变成可断言的数据，测试才能守住
// "任何词/柱都不超出可用区域、任意两个词不重叠"这两条不变量。

// WordItem 是词云里的一个词及其字号（字号由词频决定，调用方已算好）。
type WordItem struct {
	Text string
	Size float64
}

// WordBox 是布局结果：词的绘制位置与占用宽高（含词间距）。
type WordBox struct {
	Text  string
	X, Y  float64
	Size  float64
	Width float64
}

// maxCloudWords 是二维词云的词数上限。报告的高频词只有 8 个左右；
// 词太多时二维排布会挤成噪声，退回紧凑行排并分页。
const maxCloudWords = 40

// LayoutWordCloud 把词排成词云，保证：
//   - 每个词都在 [startX,maxX] × [startY,maxY] 内；
//   - 任意两个词的矩形不相交（词数 ≤ maxCloudWords 时走二维螺旋排布）；
//   - 词数更多时退回按行排布，并在超过 maxY 时另起一页；
//   - 超宽词优先缩小字号，仍放不下才按字截断（至少保留 1 个字）。
//
// widthOf 注入字体测量（真实渲染时用 gopdf.MeasureTextWidth），
// 便于测试用稳定假实现验证边界。
func LayoutWordCloud(items []WordItem, startX, startY, maxX, maxY, gap float64, widthOf func(string, float64) float64) [][]WordBox {
	if len(items) == 0 || maxX <= startX || maxY <= startY {
		return nil
	}
	if len(items) <= maxCloudWords {
		if page, ok := layoutCloud(items, startX, startY, maxX, maxY, gap, widthOf); ok {
			return [][]WordBox{page}
		}
	}
	return layoutWordRows(items, startX, startY, maxX, maxY, gap, widthOf)
}

// layoutCloud 用阿基米德螺旋从中心向外放词：第一个词（最大）居中，
// 后续词沿螺旋找第一个不与已放词相交的位置。
//
// 不用随机数：同一个 Chart 两次生成必须得到同一份 PDF。
func layoutCloud(items []WordItem, startX, startY, maxX, maxY, gap float64, widthOf func(string, float64) float64) ([]WordBox, bool) {
	availW := maxX - startX
	availH := maxY - startY
	if availW <= 0 || availH <= 0 {
		return nil, false
	}
	ordered := make([]WordItem, len(items))
	copy(ordered, items)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Size != ordered[j].Size {
			return ordered[i].Size > ordered[j].Size
		}
		return utf8.RuneCountInString(ordered[i].Text) > utf8.RuneCountInString(ordered[j].Text)
	})

	placed := make([]WordBox, 0, len(ordered))
	rects := make([]wordRect, 0, len(ordered))
	cx := (startX + maxX) / 2
	cy := (startY + maxY) / 2

	for _, item := range ordered {
		box, ok := fitWordBox(item, startX, startY, maxX, maxY, gap, widthOf)
		if !ok {
			return nil, false
		}
		// 逐步缩小字号，给词云留出空隙。
		for attempt := 0; attempt < 4; attempt++ {
			if x, y, ok := findCloudSpot(box, cx, cy, startX, startY, maxX, maxY, gap, rects); ok {
				box.X, box.Y = x, y
				placed = append(placed, box)
				rects = append(rects, wordRect{
					x0: box.X, y0: box.Y,
					x1: box.X + box.Width, y1: box.Y + box.Size*1.2,
				})
				break
			}
			box.Size *= 0.85
			if box.Size < 7 {
				return nil, false
			}
			w := widthOf(box.Text, box.Size) + gap
			if w > availW {
				return nil, false
			}
			box.Width = w
			if attempt == 3 {
				return nil, false
			}
		}
	}
	return placed, true
}

// fitWordBox 先按原字号测量；比整行还宽时缩字号，最后才截字。
func fitWordBox(item WordItem, startX, startY, maxX, maxY, gap float64, widthOf func(string, float64) float64) (WordBox, bool) {
	availW := maxX - startX
	if item.Size <= 0 || availW <= 0 {
		return WordBox{}, false
	}
	size := item.Size
	text := item.Text
	w := widthOf(text, size) + gap
	for w > availW && size > 7 {
		size *= 0.85
		w = widthOf(text, size) + gap
	}
	for w > availW && utf8.RuneCountInString(text) > 1 {
		runes := []rune(text)
		text = string(runes[:len(runes)-1])
		w = widthOf(text, size) + gap
	}
	if w > availW || size*1.2 > maxY-startY {
		return WordBox{}, false
	}
	return WordBox{Text: text, Size: size, Width: w}, true
}

type wordRect struct{ x0, y0, x1, y1 float64 }

// findCloudSpot 在螺旋线上找第一个合法位置。y 方向压扁 0.7，
// 让词云在横向更宽的报告页面里自然铺开，而不是排成一列。
func findCloudSpot(box WordBox, cx, cy, startX, startY, maxX, maxY, gap float64, placed []wordRect) (float64, float64, bool) {
	const steps = 5000
	const dTheta = 0.12
	h := box.Size * 1.2
	for i := 0; i < steps; i++ {
		theta := 0.6 + float64(i)*dTheta
		r := 0.55 * theta
		x := cx + r*math.Cos(theta) - box.Width/2
		y := cy + r*math.Sin(theta)*0.7 - h/2
		if x < startX || y < startY || x+box.Width > maxX || y+h > maxY {
			continue
		}
		ok := true
		for _, p := range placed {
			if x < p.x1+gap*0.4 && x+box.Width+gap*0.4 > p.x0 &&
				y < p.y1+gap*0.4 && y+h+gap*0.4 > p.y0 {
				ok = false
				break
			}
		}
		if ok {
			return x, y, true
		}
	}
	return 0, 0, false
}

// layoutWordRows 是词很多时的兜底：按行排布，超出页底另起一页。
func layoutWordRows(items []WordItem, startX, startY, maxX, maxY, gap float64, widthOf func(string, float64) float64) [][]WordBox {
	var pages [][]WordBox
	avail := maxX - startX
	x, y := startX, startY
	var page []WordBox

	newPage := func() {
		if len(page) > 0 {
			pages = append(pages, page)
			page = nil
		}
		x, y = startX, startY
	}

	for _, item := range items {
		size := item.Size
		if size <= 0 {
			continue
		}
		text := item.Text
		w := widthOf(text, size) + gap
		// 单词比整行还宽：按字截断，直到放得下（至少留 1 字）。
		for w > avail && len([]rune(text)) > 1 {
			runes := []rune(text)
			text = string(runes[:len(runes)-1])
			w = widthOf(text, size) + gap
		}
		if w > avail {
			continue // 单个字都放不下（字号过大）：跳过，不画出界
		}
		// 当前行放不下：换行。
		if x+w > maxX {
			x = startX
			y += size + gap
		}
		// 页底放不下：另起一页；单页都放不下的大字号直接跳过，不画出界。
		if y+size*1.2 > maxY {
			newPage()
			if y+size*1.2 > maxY {
				continue
			}
		}
		page = append(page, WordBox{Text: text, X: x, Y: y, Size: size, Width: w})
		x += w
	}
	if len(page) > 0 {
		pages = append(pages, page)
	}
	return pages
}

// BarItem 是柱状图的一根柱。
type BarItem struct {
	Value  float64
	Height float64 // 柱高（由 LayoutBars 填充）
	Top    float64 // 柱顶 y（由 LayoutBars 填充）
}

// LayoutBars 计算柱高与柱顶，保证：
//   - 负值按 0 处理，不产生穿过基线的负柱；
//   - 最大柱高不超过 maxH（调用方已为顶部标注留好空间）；
//   - 全部非正值时不画柱（返回 false）。
func LayoutBars(values []float64, baseY, maxH float64) ([]BarItem, bool) {
	if len(values) == 0 || maxH <= 0 {
		return nil, false
	}
	peak := 0.0
	for _, v := range values {
		if v > peak {
			peak = v
		}
	}
	if peak <= 0 {
		return nil, false
	}
	out := make([]BarItem, len(values))
	for i, v := range values {
		if v < 0 {
			v = 0
		}
		h := maxH * v / peak
		out[i] = BarItem{Value: v, Height: h, Top: baseY - h}
	}
	return out, true
}
