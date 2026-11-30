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

const (
	chartH    = 150.0 // 图表高度
	chartLeft = marginL + 4
)

// drawChart 根据类型分派到具体绘制；任何图都先 ensureSpace，避免跨页断裂。
func (r *runner) drawChart(c Chart) {
	if len(c.Values) == 0 || len(c.Labels) != len(c.Values) {
		return
	}
	r.ensureSpace(chartH + lineH*2)
	if c.Title != "" {
		r.setFont(11)
		r.pdf.SetXY(chartLeft, r.y)
		_ = r.cell(truncate(c.Title, 30))
		r.y += lineH
	}
	switch c.Type {
	case "radar":
		r.drawRadar(c)
	case "cost":
		r.drawCostChart(c)
	case "price":
		r.drawBarChart(c)
	case "words":
		r.drawWordChart(c)
	default:
		return
	}
	r.y += paraGap
}

// drawRadar 画五维雷达：同心多边形网格 + 数据多边形 + 轴标签 + 数值。
func (r *runner) drawRadar(c Chart) {
	n := len(c.Values)
	if n < 3 {
		return
	}
	cx := pageW / 2
	cy := r.y + chartH/2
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
	r.setFont(8)
	for i, label := range c.Labels {
		angle := -math.Pi/2 + float64(i)*2*math.Pi/float64(n)
		lx := cx + (radius+16)*math.Cos(angle)
		ly := cy + (radius+12)*math.Sin(angle)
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
		clr := chartPalette[i%len(chartPalette)]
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
		clr := chartPalette[i%len(chartPalette)]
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
func (r *runner) drawBarChart(c Chart) {
	max := 0.0
	for _, v := range c.Values {
		if v > max {
			max = v
		}
	}
	if max <= 0 {
		return
	}
	slot := (pageW - marginL - marginR - 20) / float64(len(c.Values))
	barW := math.Min(slot*0.6, 42)
	baseY := r.y + chartH - 18
	// 柱高上限给顶部标注留 24pt：单条报价时标注仍落在图内，不会压章节标题。
	maxH := chartH - 42
	r.pdf.SetLineWidth(0.5)
	r.pdf.SetStrokeColor(214, 214, 208)
	r.pdf.Line(chartLeft, baseY, chartLeft+slot*float64(len(c.Values)), baseY)
	r.setFont(8)
	for i, v := range c.Values {
		// 负值按 0 处理：报价不会是负数，画负柱会穿过基线造成误读。
		if v < 0 {
			v = 0
		}
		h := maxH * v / max
		x := chartLeft + slot*float64(i) + (slot-barW)/2
		clr := chartPalette[i%len(chartPalette)]
		r.pdf.SetFillColor(clr[0], clr[1], clr[2])
		if h > 0 {
			r.pdf.Rectangle(x, baseY-h, x+barW, baseY, "F", 0, 0)
		}
		// 价格标注放柱顶上方、深色：柱高上限留出 14pt 给标注，
		// 单条报价（h=maxH）也不会压到章节标题。
		labelY := baseY - h - 12
		if labelY < r.y+2 {
			labelY = r.y + 2
		}
		r.pdf.SetXY(x-6, labelY)
		_ = r.cell(shortNum(v))
		// 供应商名（短名）。
		r.pdf.SetXY(x-10, baseY+5)
		_ = r.cell(truncate(c.Labels[i], 6))
	}
	r.y += chartH
	r.setFont(bodySize)
	r.pdf.SetLineWidth(0.2)
}

// drawWordChart 画高频词：按词频给不同字号排成"词云"（非重叠简单网格）。
func (r *runner) drawWordChart(c Chart) {
	peak := 0.0
	for _, v := range c.Values {
		if v > peak {
			peak = v
		}
	}
	lastSize := bodySize
	x := chartLeft
	y := r.y + 12
	avail := pageW - marginL - marginR
	for i, word := range c.Labels {
		size := 10 + 10*(c.Values[i]/peak)
		lastSize = size
		r.setFont(size)
		clr := chartPalette[i%len(chartPalette)]
		r.pdf.SetTextColor(clr[0], clr[1], clr[2])
		// 用真实字体度量宽度，不按字数估算——估算会让长词溢出页边。
		w, err := r.pdf.MeasureTextWidth(word)
		if err != nil {
			w = float64(len([]rune(word))) * size * 0.9
		}
		w += 12 // 词间距
		if x+w > chartLeft+avail {
			x = chartLeft
			y += size + 6
			// 换行后仍需确认本行放得下；超宽词截断到可用宽度。
			if w > avail {
				word = truncate(word, max(4, int(avail/(size*0.95))))
				w, _ = r.pdf.MeasureTextWidth(word)
				w += 12
			}
		}
		// 接近页底时新起一页，避免词云被页脚切断。
		if y > pageH-marginB-size {
			r.drawFooter()
			r.addPage()
			x, y = chartLeft, marginT
		}
		r.pdf.SetXY(x, y)
		_ = r.cell(word)
		x += w
	}
	r.setFont(bodySize)
	r.pdf.SetTextColor(31, 31, 29)
	r.y = y + lastSize + 16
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
