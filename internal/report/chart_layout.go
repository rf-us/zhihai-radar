package report

// 图表布局的纯函数：只算坐标，不碰 PDF。
//
// 抽出来的原因：词云溢出页边、柱状图标注压标题这两个 bug 都是坐标计算错误，
// 只能在画出来之后靠肉眼发现。把布局变成可断言的数据，测试才能守住
// "任何词/柱都不超出可用区域"这条不变量。

// WordItem 是词云里的一个词及其字号（字号由词频决定，调用方已算好）。
type WordItem struct {
	Text string
	Size float64
}

// WordBox 是布局结果：词的绘制位置与占用宽度（含词间距）。
type WordBox struct {
	Text  string
	X, Y  float64
	Size  float64
	Width float64
}

// LayoutWordCloud 把词按行排布成词云，保证：
//   - 每个词右边界不超过 maxX（超宽词按字截断，至少保留 1 个字）；
//   - 同一行内不重叠；
//   - 超出 maxY 时另起一页，返回按页分组的盒子。
//
// widthOf 注入字体测量（真实渲染时用 gopdf.MeasureTextWidth），
// 便于测试用稳定假实现验证边界。
func LayoutWordCloud(items []WordItem, startX, startY, maxX, maxY, gap float64, widthOf func(string, float64) float64) [][]WordBox {
	var pages [][]WordBox
	if len(items) == 0 || maxX <= startX {
		return pages
	}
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
		// 页底放不下：另起一页。
		if y+size > maxY {
			newPage()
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
