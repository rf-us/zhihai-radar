package report

// 版式档位：分页不靠手调单个数值，渲染后按末页填充率自动选档。
//
// 背景：内容量会随数据变化，手工调图表高度/间距只是一次性修。
// 这里把行距、段距、图表高度、标题间距做成档位，Render 先按标准档排；
// 如果末页只剩一点点内容（孤页），自动换紧凑档重排，减少页数浪费。
type layoutProfile struct {
	Name       string
	LineH      float64
	ParaGap    float64
	ChartH     float64
	HeadingGap float64
}

var layoutProfiles = []layoutProfile{
	// 标准：正常阅读节奏
	{Name: "balanced", LineH: 16.0, ParaGap: 8.0, ChartH: 122.0, HeadingGap: 6.0},
	// 紧凑：末页太空时用，压行距与图表高度，尽量把内容收回上一页
	{Name: "compact", LineH: 15.2, ParaGap: 6.0, ChartH: 108.0, HeadingGap: 4.0},
	// 紧凑+：还收不回来时再压一档；10.5pt 正文配 14.8pt 行高仍可读。
	{Name: "tight", LineH: 14.8, ParaGap: 5.0, ChartH: 98.0, HeadingGap: 3.0},
}

// scaled 按比例压缩档位，并设可读性下限（10.5pt 正文最小 13.5pt 行高）。
func (l layoutProfile) scaled(f float64) layoutProfile {
	minLineH := 13.5
	out := layoutProfile{
		Name:       "adaptive",
		LineH:      l.LineH * f,
		ParaGap:    l.ParaGap * f,
		ChartH:     l.ChartH * f,
		HeadingGap: l.HeadingGap * f,
	}
	if out.LineH < minLineH {
		out.LineH = minLineH
	}
	if out.ParaGap < 3 {
		out.ParaGap = 3
	}
	if out.ChartH < 88 {
		out.ChartH = 88
	}
	if out.HeadingGap < 2 {
		out.HeadingGap = 2
	}
	// 放大方向也要有上限，避免为了填末页把版面拉散。
	if out.LineH > 20 {
		out.LineH = 20
	}
	if out.ParaGap > 14 {
		out.ParaGap = 14
	}
	if out.ChartH > 170 {
		out.ChartH = 170
	}
	if out.HeadingGap > 12 {
		out.HeadingGap = 12
	}
	return out
}

// pageFill 是内容区填充率：0 表示空白页，1 表示写到底。
func pageFill(lastContentY float64) float64 {
	usable := pageH - marginB - marginT
	if usable <= 0 {
		return 0
	}
	fill := (lastContentY - marginT) / usable
	if fill < 0 {
		return 0
	}
	if fill > 1 {
		return 1
	}
	return fill
}
