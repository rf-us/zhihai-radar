package report

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/signintech/gopdf"
)

// 图表配色：与界面 DESIGN.md 的五维固定色同源，仅用于图形，不写正文颜色。
var chartPalette = [][3]uint8{
	{194, 65, 12},  // 需求热度
	{185, 28, 28},  // 痛点强度
	{15, 118, 110}, // 趋势信号
	{29, 78, 216},  // 竞争供给
	{109, 40, 217}, // 成本可行性
	{31, 31, 29},   // 中性
}

// monoPalette 是低饱和灰阶：成本构成/报价图统一用它，
// 避免一份商业报告里出现五颜六色的柱子。
var monoPalette = [][3]uint8{
	{47, 47, 44}, {95, 95, 89}, {130, 130, 122},
	{160, 160, 150}, {188, 188, 178}, {210, 210, 200},
}

const (
	chartLeft = marginL + 4
)

// drawChart 根据类型分派到具体绘制；任何图都先 ensureSpace，避免跨页断裂。
func (r *runner) drawChart(c Chart) {
	if len(c.Values) == 0 || len(c.Labels) != len(c.Values) {
		return
	}
	need := r.chartH + r.lineH*2
	// 词云需要一块方一点的区域；按图表档位预留，避免标题在页底、云被推到下一页。
	if c.Type == "words" && len(c.Values) <= maxCloudWords {
		need = 160 + r.lineH*2
	}
	r.ensureSpace(need)
	// 词很多时按行排布并分页：先换页再画标题，标题才不会留在上一页。
	if c.Type == "words" && len(c.Values) > maxCloudWords && r.y > marginT+1 {
		r.drawFooter()
		r.addPage()
	}
	if c.Title != "" {
		r.setFont(11)
		r.pdf.SetXY(chartLeft, r.y)
		_ = r.cell(truncate(c.Title, 30))
		r.y += r.lineH
	}
	switch c.Type {
	case "radar":
		r.drawRadar(c)
	case "score":
		r.drawScoreChart(c)
	case "cost":
		r.drawCostChart(c)
	case "price":
		r.drawBarChart(c)
	case "words":
		r.drawWordChart(c)
	default:
		return
	}
	r.y += r.paraGap
}

// drawScoreChart 画评分：横向评分条，比雷达图更像正经报告。
// 每行 = 维度名 + 灰色轨道 + 深色条 + 分数（未测算写"未测"，不画 0 分）。
func (r *runner) drawScoreChart(c Chart) {
	n := len(c.Labels)
	if n == 0 {
		return
	}
	const rowH = 18.0
	labelW := 62.0
	numW := 34.0
	trackX := chartLeft + labelW
	trackW := pageW - marginR - numW - trackX
	if trackW < 60 {
		return
	}
	r.setFont(9)
	for i, label := range c.Labels {
		y := r.y + float64(i)*rowH
		// 维度名
		r.pdf.SetTextColor(90, 90, 86)
		r.pdf.SetXY(chartLeft, y)
		_ = r.cell(truncate(label, 6))
		// 轨道
		r.pdf.SetFillColor(235, 235, 231)
		r.pdf.Rectangle(trackX, y+2, trackX+trackW, y+8, "F", 0, 0)
		// 条与分数
		missing := i < len(c.Missing) && c.Missing[i]
		if missing {
			r.pdf.SetTextColor(138, 138, 131)
			r.pdf.SetXY(pageW-marginR-numW, y)
			_ = r.cell("未测")
			continue
		}
		v := c.Values[i]
		if v < 0 {
			v = 0
		}
		if v > 100 {
			v = 100
		}
		r.pdf.SetFillColor(58, 58, 54)
		if v > 0 {
			r.pdf.Rectangle(trackX, y+2, trackX+trackW*v/100, y+8, "F", 0, 0)
		}
		r.pdf.SetTextColor(31, 31, 29)
		r.pdf.SetXY(pageW-marginR-numW, y)
		_ = r.cell(shortNum(v))
	}
	r.y += float64(n)*rowH + 6
	r.pdf.SetTextColor(31, 31, 29)
	r.setFont(bodySize)
}

// drawRadar 画五维雷达：同心多边形网格 + 数据多边形 + 轴标签 + 数值。
func (r *runner) drawRadar(c Chart) {
	n := len(c.Values)
	if n < 3 {
		return
	}
	cx := pageW / 2
	cy := r.y + r.chartH/2
	radius := 52.0
	// 网格：20/40/60/80/100 五圈。
	r.pdf.SetLineWidth(0.5)
	r.pdf.SetStrokeColor(214, 214, 208)
	for ring := 1; ring <= 5; ring++ {
		pts := radarPoints(cx, cy, radius*float64(ring)/5, n)
		r.pdf.Polygon(pts, "D")
	}
	// 轴线。
	for i := 0; i < n; i++ {
		angle := -math.Pi/2 + float64(i)*2*math.Pi/float64(n)
		r.pdf.Line(cx, cy, cx+radius*math.Cos(angle), cy+radius*math.Sin(angle))
	}
	// 数据多边形：用统一主色填充，半透明效果用浅色近似（gopdf 无 alpha）。
	data := make([]float64, n)
	for i, v := range c.Values {
		data[i] = math.Max(0, math.Min(100, v)) / 100
	}
	clr := chartPalette[0]
	r.pdf.SetFillColor(clr[0]/3+170, clr[1]/3+170, clr[2]/3+170)
	r.pdf.Polygon(radarPointsScaled(cx, cy, radius, n, data), "FD")
	r.pdf.SetStrokeColor(clr[0], clr[1], clr[2])
	r.pdf.SetLineWidth(1.2)
	r.pdf.Polygon(radarPointsScaled(cx, cy, radius, n, data), "D")
	// 顶点：未测算的轴不画实心顶点，改画空心标记，避免被读成 0 分。
	isMissing := func(i int) bool {
		return i < len(c.Missing) && c.Missing[i]
	}
	for i, val := range data {
		angle := -math.Pi/2 + float64(i)*2*math.Pi/float64(n)
		px, py := cx+radius*val*math.Cos(angle), cy+radius*val*math.Sin(angle)
		if isMissing(i) {
			r.pdf.SetStrokeColor(138, 138, 131)
			r.pdf.Oval(px-2, py-2, px+2, py+2)
			r.pdf.SetStrokeColor(clr[0], clr[1], clr[2])
		} else {
			r.pdf.SetFillColor(clr[0], clr[1], clr[2])
			r.pdf.Oval(px-2, py-2, px+2, py+2)
		}
	}
	// 轴标签与数值：未测算的轴写「未测」而不是 0。
	r.setFont(9.5)
	for i, label := range c.Labels {
		angle := -math.Pi/2 + float64(i)*2*math.Pi/float64(n)
		lx := cx + (radius+16)*math.Cos(angle)
		ly := cy + (radius+12)*math.Sin(angle)
		dimColor := chartPalette[i%len(chartPalette)]
		r.pdf.SetTextColor(dimColor[0], dimColor[1], dimColor[2])
		r.pdf.SetXY(lx-24, ly)
		_ = r.cell(truncate(label, 6))
		if i < len(c.Values) {
			r.pdf.SetXY(lx-24, ly+10)
			if isMissing(i) {
				r.pdf.SetTextColor(138, 138, 131)
				_ = r.cell("未测")
				r.pdf.SetTextColor(31, 31, 29)
			} else {
				_ = r.cell(shortNum(c.Values[i]))
			}
		}
	}
	r.setFont(bodySize)
	r.pdf.SetLineWidth(0.2)
	// 推进到图底：雷达是居中绘制的，不推进会让下一节压在图上。
	r.y = cy + radius + 20
}

// drawCostChart 画成本构成：横向堆叠条 + 图例（金额与占比）。
func (r *runner) drawCostChart(c Chart) {
	total := 0.0
	for _, v := range c.Values {
		total += v
	}
	if total <= 0 {
		return
	}
	barW := pageW - marginL - marginR - 20
	barY := r.y + 12
	x := chartLeft
	r.pdf.SetLineWidth(0.3)
	for i, v := range c.Values {
		w := barW * v / total
		if w < 1 {
			continue
		}
		clr := monoPalette[i%len(monoPalette)]
		r.pdf.SetFillColor(clr[0], clr[1], clr[2])
		r.pdf.Rectangle(x, barY, x+w, barY+16, "F", 0, 0)
		x += w
	}
	// 图例：两列，显示名称 / 金额 / 占比。
	r.setFont(8)
	legendY := barY + 24
	colW := (pageW - marginL - marginR) / 2
	for i, label := range c.Labels {
		col := i % 2
		row := i / 2
		lx := chartLeft + float64(col)*colW
		ly := legendY + float64(row)*13
		clr := monoPalette[i%len(monoPalette)]
		r.pdf.SetFillColor(clr[0], clr[1], clr[2])
		r.pdf.Rectangle(lx, ly+3, lx+6, ly+9, "F", 0, 0)
		r.pdf.SetXY(lx+10, ly)
		_ = r.cell(truncate(label, 8))
		r.pdf.SetXY(lx+colW*0.62, ly)
		_ = r.cell(shortNum(c.Values[i]))
	}
	r.y += 24 + float64((len(c.Labels)+1)/2)*13
	r.setFont(bodySize)
}

// drawBarChart 画报价总价柱状图：竖向柱 + 供应商/价格标注。
// 柱高与柱顶由 LayoutBars 计算（可单测），这里只负责画。
func (r *runner) drawBarChart(c Chart) {
	baseY := r.y + r.chartH - 16
	// 柱高上限给顶部标注留 24pt：单条报价时标注仍落在图内，不会压章节标题。
	maxH := r.chartH - 40
	bars, ok := LayoutBars(c.Values, baseY, maxH)
	if !ok {
		return
	}
	slot := (pageW - marginL - marginR - 20) / float64(len(bars))
	barW := math.Min(slot*0.6, 42)
	r.pdf.SetLineWidth(0.5)
	r.pdf.SetStrokeColor(214, 214, 208)
	r.pdf.Line(chartLeft, baseY, chartLeft+slot*float64(len(bars)), baseY)
	r.setFont(8)
	for i, bar := range bars {
		x := chartLeft + slot*float64(i) + (slot-barW)/2
		clr := [3]uint8{170, 170, 162}
		if i == 0 {
			clr = [3]uint8{31, 31, 29}
		}
		r.pdf.SetFillColor(clr[0], clr[1], clr[2])
		if bar.Height > 0 {
			r.pdf.Rectangle(x, bar.Top, x+barW, baseY, "F", 0, 0)
		}
		// 价格标注放柱顶上方、深色：maxH 已留出标注空间，夹紧兜底不压章节标题。
		labelY := bar.Top - 12
		if labelY < r.y+2 {
			labelY = r.y + 2
		}
		r.pdf.SetXY(x-6, labelY)
		_ = r.cell(shortNum(bar.Value))
		// 供应商名（短名）。
		r.pdf.SetXY(x-10, baseY+5)
		_ = r.cell(truncate(c.Labels[i], 6))
	}
	r.y += r.chartH
	r.setFont(bodySize)
	r.pdf.SetLineWidth(0.2)
}

// drawWordChart 画高频词：二维词云，字号随词频变化，词与词不重叠。
// 排布交给 LayoutWordCloud（可单测边界/碰撞），这里只负责测量与绘制。
func (r *runner) drawWordChart(c Chart) {
	peak := 0.0
	for _, v := range c.Values {
		if v > peak {
			peak = v
		}
	}
	if peak <= 0 {
		return
	}
	items := make([]WordItem, len(c.Labels))
	for i, word := range c.Labels {
		// 词频决定字号，排名给一点额外梯度：频次接近时（8/4/4/4…）
		// 词云仍能看出主次，而不是所有词一样大、排成三行正文。
		size := 11 + 9*math.Sqrt(c.Values[i]/peak)
		if n := len(c.Labels); n > 1 {
			size += 5 * float64(n-i) / float64(n)
		}
		items[i] = WordItem{Text: word, Size: size}
	}
	// 用真实字体度量宽度，不按字数估算——估算会让长词溢出页边。
	widthOf := func(text string, size float64) float64 {
		_ = r.pdf.SetFontSize(size)
		w, err := r.pdf.MeasureTextWidth(text)
		if err != nil {
			return float64(len([]rune(text))) * size * 0.9
		}
		return w
	}
	avail := pageW - marginL - marginR
	top := r.y + 12
	maxY := pageH - marginB - 8
	if len(items) <= maxCloudWords {
		// 词云的可用高度按图表档位收紧：8 个词不需要占满整页，
		// 否则云会被居中到页面下半部，和上面的结论隔出一大块空白。
		cloudH := r.chartH
		if cloudH < 160 {
			cloudH = 160
		}
		if top+cloudH < maxY {
			maxY = top + cloudH
		}
	}
	pages := LayoutWordCloud(items, chartLeft, top, chartLeft+avail, maxY, 8, widthOf)
	if len(pages) == 0 {
		return
	}
	for pi, boxes := range pages {
		if pi > 0 {
			// 先把上一页的内容底部交给页脚，再换页；否则多页词云的
			// 末页填充率会把整页误判成"只写了一行"。
			r.drawFooter()
			r.addPage()
		}
		pageBottom := top
		r.pdf.SetTextColor(58, 58, 54)
		for _, box := range boxes {
			r.setFont(box.Size)
			r.pdf.SetXY(box.X, box.Y)
			_ = r.pdf.Cell(&gopdf.Rect{W: box.Width, H: box.Size * 1.2}, box.Text)
			if b := box.Y + box.Size*1.2; b > pageBottom {
				pageBottom = b
			}
		}
		r.y = pageBottom
	}
	r.y += 16
	r.setFont(bodySize)
	r.pdf.SetTextColor(31, 31, 29)
}

// radarPoints 返回半径 radius 的等分顶点。
func radarPoints(cx, cy, radius float64, n int) []gopdf.Point {
	pts := make([]gopdf.Point, n)
	for i := 0; i < n; i++ {
		angle := -math.Pi/2 + float64(i)*2*math.Pi/float64(n)
		pts[i] = gopdf.Point{X: cx + radius*math.Cos(angle), Y: cy + radius*math.Sin(angle)}
	}
	return pts
}

// radarPointsScaled 按各维取值缩放顶点。
func radarPointsScaled(cx, cy, radius float64, n int, values []float64) []gopdf.Point {
	pts := make([]gopdf.Point, n)
	for i := 0; i < n; i++ {
		angle := -math.Pi/2 + float64(i)*2*math.Pi/float64(n)
		pts[i] = gopdf.Point{X: cx + radius*values[i]*math.Cos(angle), Y: cy + radius*values[i]*math.Sin(angle)}
	}
	return pts
}

// shortNum 把数值压成不超过 6 字符的显示串（图表标注用）。
func shortNum(v float64) string {
	s := strconv.FormatFloat(v, 'f', 2, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "" || s == "-" {
		s = "0"
	}
	if len(s) > 6 {
		s = fmt.Sprintf("%.0f", v)
	}
	return s
}
