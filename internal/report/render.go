package report

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/signintech/gopdf"
)

// 字体与子集字符清单随二进制嵌入：评委机器不需要装字体，也不需要 Python。
//
//go:embed assets/font/NotoSansSC-Regular.ttf
var fontBytes []byte

//go:embed assets/font/subset-chars.txt
var subsetChars string

const (
	family = "noto"

	pageW = 499.0 // B5 pt
	pageH = 709.0

	marginL = 36.0
	marginR = 36.0
	marginT = 36.0
	marginB = 40.0

	bodySize          = 12.0
	sourceSize        = 9.5
	evidenceTitleSize = 14.0
	headingSize       = 19.0
	verdictSize       = 22.0
	metricSize        = 15.0
	nextStepSize      = 15.0
	labelSize         = 11.5
)

// RenderResult 是渲染产物与缺字告警。
type RenderResult struct {
	PDF []byte

	// MissingRunes 是被替换成占位符的字符及次数（子集外字符）。
	MissingRunes map[rune]int
	// MissingCount 是缺字总数，写进报告末尾告警。
	MissingCount int
	// Pages 是实际页数。
	Pages int
	// LastPageFill 是最后一页的内容填充率（0–1）；用来发现"孤页"。
	LastPageFill float64
	// SplitTableHeaders 是表头与首行被分到两页的次数（应为 0）。
	SplitTableHeaders int
	// TotalContentH 是全文内容总高度（pt），用于估算要压缩多少。
	TotalContentH float64
}

// Render 把 Document 渲染为 PDF 字节。
//
// 可复现性：渲染器不读时钟；生成时间完全来自 doc.Meta.GeneratedAt。
// 同一 Document 渲染两次，除注入的时间戳外字节一致。
// lastPageMinFill 是末页最低填充率：低于它就用更紧凑档位重排，
// 避免最后一页只剩一两行（孤页）。
const lastPageMinFill = 0.40

// Render 把 Document 渲染为 PDF 字节。
//
// 分页策略：先按标准档排；若末页填充率低于 lastPageMinFill，换更紧凑档位重排。
// 这样内容增减时不需要手工调行距/图表高度。
//
// 可复现性：渲染器不读时钟；生成时间完全来自 doc.Meta.GeneratedAt。
// 同一 Document 在相同档位下渲染两次字节一致。
func Render(doc Document) (RenderResult, error) {
	if err := validate(doc); err != nil {
		return RenderResult{}, err
	}

	cleaned, missing := substituteMissing(doc)
	totalMissing := 0
	for _, n := range missing {
		totalMissing += n
	}

	// 自适应分页：先按标准档排；若末页只剩一点内容，
	// 按"总内容高度 / 去掉末页后的容量"算出需要的压缩比，重排一次。
	// 最多尝试 3 次，并设可读性下限，避免为了凑页把字挤成一团。
	lay := layoutProfiles[0]
	usable := pageH - marginB - marginT
	var best RenderResult
	for attempt := 0; attempt < 3; attempt++ {
		res, err := renderWith(cleaned, lay, totalMissing)
		if err != nil {
			return RenderResult{}, err
		}
		res.MissingRunes = missing
		res.MissingCount = totalMissing
		if best.PDF == nil || betterLayout(res, best) {
			best = res
		}
		if res.Pages == 1 || res.LastPageFill >= lastPageMinFill {
			return res, nil
		}
		if res.TotalContentH <= 0 {
			break
		}
		// 方向一：能压就压进 pages-1 页（减少一页）。
		target := float64(res.Pages-1) * usable
		scale := target / res.TotalContentH * 0.98
		if attempt == 0 && scale >= 0.85 && scale < 0.999 {
			lay = lay.scaled(scale)
			continue
		}
		// 方向二：压不动就把末页撑到约 55% 满，避免"孤页只剩几行"。
		want := float64(res.Pages-1)*usable + 0.55*usable
		factor := want / res.TotalContentH
		if factor > 1.35 {
			factor = 1.35
		}
		if factor < 1.05 {
			break
		}
		lay = lay.scaled(factor)
	}
	return best, nil
}

// betterLayout：页数更少优先；页数相同取末页填充率更高的。
func betterLayout(a, b RenderResult) bool {
	if a.Pages != b.Pages {
		return a.Pages < b.Pages
	}
	return a.LastPageFill > b.LastPageFill
}

// renderWith 用指定档位渲染一份已做缺字替换的文档。
func renderWith(doc Document, lay layoutProfile, missing int) (RenderResult, error) {
	var out RenderResult
	pdf := new(gopdf.GoPdf)
	pdf.Start(gopdf.Config{PageSize: gopdf.Rect{W: pageW, H: pageH}})
	// PDF 元数据：分享给客户时浏览器标签与属性里显示的是真实报告名。
	// 时间取自注入的 GeneratedAt，不读时钟，保证可复现。
	createdAt, _ := time.Parse(time.RFC3339, doc.Meta.GeneratedAt)
	pdf.SetInfo(gopdf.PdfInfo{
		Title:        doc.Title,
		Author:       "知海选品雷达",
		Subject:      "出海选品调研报告",
		Creator:      "知海选品雷达",
		Producer:     "gopdf",
		CreationDate: createdAt,
	})
	if err := pdf.AddTTFFontData(family, fontBytes); err != nil {
		return out, fmt.Errorf("嵌入中文字体失败：%w", err)
	}
	if err := pdf.SetFont(family, "", bodySize); err != nil {
		return out, fmt.Errorf("设置字体失败：%w", err)
	}

	r := &runner{
		pdf: pdf, doc: doc, lay: lay,
		lineH: lay.LineH, paraGap: lay.ParaGap, chartH: lay.ChartH, headingGap: lay.HeadingGap,
	}
	r.addPage()
	r.drawCover()

	for _, sec := range doc.Sections {
		need := r.lineH * 4
		if sec.Chart != nil && sec.Key != "supply" {
			need += r.chartH // 标题与图尽量同页，避免图被推到下一页
		}
		switch sec.Key {
		case "demand":
			if len(sec.Evidence) > 0 {
				first := sec.Evidence[0]
				title := r.wrap(first.Title, marginL, evidenceTitleSize)
				summary := r.wrap(strings.TrimSpace(first.Summary), marginL, bodySize)
				lead := r.wrap(sec.Lead, marginL, bodySize)
				need = max(need, r.lineH*float64(len(title)+len(summary)+len(lead)+3)+r.paraGap)
			}
		case "words":
			if sec.Table != nil {
				need = r.lineH*float64(len(r.wrap(sec.Lead, marginL, bodySize))+2) + r.paraGap
				for _, bullet := range sec.Bullets {
					need += r.lineH * float64(len(r.wrap(bullet, marginL+12, bodySize)))
				}
				need += (r.lineH + 8) * float64(len(sec.Table.Rows)+1)
			}
		}
		if need > pageH-marginB-marginT {
			need = r.lineH * 4
		}
		r.ensureSpace(need)
		r.drawHeading(sec.Heading)
		summary := sec.Key == "summary" && len(sec.Metrics) > 0
		if summary {
			// 结论章：判断、关键数字、下一步先于依据，字号逐级回落。
			if sec.Lead != "" {
				r.drawLead(sec.Lead, verdictSize)
			}
			r.drawMetrics(sec.Metrics)
			if sec.NextStep != "" {
				r.drawNextStep(sec.NextStep)
			}
			if len(sec.Bullets) > 0 {
				r.drawSectionLabel("依据")
			}
			for _, b := range sec.Bullets {
				r.drawBullet(b)
			}
		} else {
			if sec.Lead != "" {
				if sec.NextStep != "" {
					r.drawParagraph("判断　" + sec.Lead)
				} else {
					r.drawParagraph(sec.Lead)
				}
			}
			if sec.NextStep != "" && len(sec.Bullets) != 0 {
				r.ensureSpace(r.lineH * 2)
				r.drawLine("依据", marginL, bodySize)
			}
			for _, b := range sec.Bullets {
				r.drawBullet(b)
			}
			if sec.NextStep != "" {
				r.drawNextStep(sec.NextStep)
			}
		}
		// 供应链一节表格是主数据、图是辅助：先表后图能少留白；
		// 其他章节先图后表，图和结论挨着。
		if sec.Key == "supply" {
			if sec.Table != nil {
				r.drawTable(*sec.Table)
			}
			if sec.Chart != nil {
				r.drawChart(*sec.Chart)
			}
		} else {
			if sec.Chart != nil {
				r.drawChart(*sec.Chart)
			}
			if sec.Table != nil {
				r.drawTable(*sec.Table)
			}
		}
		for index, ev := range sec.Evidence {
			r.drawEvidence(ev, index == 0)
		}
		if r.y > marginB+r.lineH {
			r.y += r.paraGap
		}
	}

	// 缺字告警（issue #7 要求文档末尾输出）。
	if missing > 0 {
		r.ensureSpace(r.lineH * 2)
		r.drawParagraph(fmt.Sprintf("有 %d 个字符不在当前字体子集中，已显示为 □。", missing))
	}

	r.drawFooter() // 最后一页页脚

	var buf bytes.Buffer
	if _, err := pdf.WriteTo(&buf); err != nil {
		return out, fmt.Errorf("生成 PDF 失败：%w", err)
	}
	out.PDF = buf.Bytes()
	out.Pages = r.pages
	out.LastPageFill = pageFill(r.lastContentY)
	out.SplitTableHeaders = r.splitHeaders
	usable := pageH - marginB - marginT
	if r.pages > 0 {
		out.TotalContentH = float64(r.pages-1)*usable + (r.lastContentY - marginT)
	}
	return out, nil
}

// validate 检查必要字段，避免生成一份没有标题与时间的空报告。
func validate(doc Document) error {
	if strings.TrimSpace(doc.Title) == "" {
		return errors.New("报告标题不能为空")
	}
	if strings.TrimSpace(doc.Meta.GeneratedAt) == "" {
		return errors.New("生成时间不能为空（可复现性要求由调用方注入）")
	}
	if len(doc.Sections) == 0 {
		return errors.New("报告至少需要一节")
	}
	return nil
}

// runner 持有分页状态与当前 y 坐标。
type runner struct {
	pdf     *gopdf.GoPdf
	doc     Document
	y       float64
	pages   int
	missing int

	lay layoutProfile // 当前版式档位

	lineH      float64
	paraGap    float64
	chartH     float64
	headingGap float64

	lastContentY float64 // 最后一页内容底部
	splitHeaders int     // 表头与首行跨页次数
}

// addPage 开新页。gopdf 的 Start() 不隐式建首页，必须显式 AddPage()；
// 漏掉这一步时写文本会解引用空 content 而 panic（实测所有字体都崩）。
func (r *runner) addPage() {
	r.pdf.AddPage()
	r.pages++
	r.pdf.SetTextColor(31, 31, 29)
	_ = r.pdf.SetFontSize(bodySize)
	r.y = marginT
}

// drawFooter 在当前页底部写页码。调用时机：换页前与全文收尾，均对应当前 r.pages。
func (r *runner) drawFooter() {
	// 记录本页内容底部：末页填充率据此计算。
	r.lastContentY = r.y
	r.pdf.SetTextColor(107, 107, 102)
	_ = r.pdf.SetFontSize(sourceSize)
	label := fmt.Sprint(r.pages)
	width, _ := r.pdf.MeasureTextWidth(label)
	r.pdf.SetXY(pageW-marginR-width, pageH-28)
	_ = r.cell(label)
	r.pdf.SetTextColor(31, 31, 29)
	_ = r.pdf.SetFontSize(bodySize)
}

func (r *runner) ensureSpace(need float64) {
	if r.y+need <= pageH-marginB {
		return
	}
	r.drawFooter()
	r.addPage()
}

func (r *runner) setFont(size float64) {
	_ = r.pdf.SetFontSize(size)
}

// cell 用真实 Rect 写单行文本。gopdf 子集字体路径下 Cell(nil,...) 会解引用
// 空矩形而 panic，必须给有尺寸的 Rect；超宽文本由 truncate 提前截断。
func (r *runner) cell(text string) error {
	return r.pdf.Cell(&gopdf.Rect{W: pageW - marginL - marginR, H: r.lineH}, text)
}

func (r *runner) cellSized(text string, left, size, height float64) error {
	_ = size
	return r.pdf.Cell(&gopdf.Rect{W: pageW - left - marginR, H: height}, text)
}

func (r *runner) drawCover() {
	for _, line := range r.wrap(r.doc.Title, marginL, 24) {
		r.drawLine(line, marginL, 24)
		r.y += 10
	}
	r.y += r.paraGap
	line1 := "关键词：" + r.doc.Meta.Keyword
	if r.doc.Meta.Market != "" {
		line1 += "　目标市场：" + r.doc.Meta.Market
	}
	line2 := "数据快照：" + r.doc.Meta.SnapshotAt
	if r.doc.Meta.Source != "" {
		line2 += "　来源：" + r.doc.Meta.Source
	}
	r.pdf.SetTextColor(78, 78, 75)
	for _, meta := range []string{line1, line2} {
		for _, line := range r.wrap(meta, marginL, sourceSize) {
			r.drawLine(line, marginL, sourceSize)
		}
	}
	r.pdf.SetTextColor(31, 31, 29)
	r.y += r.paraGap
}

func (r *runner) drawHeading(text string) {
	// 章节之间留白，并避免标题单独落在页底。
	r.y += 6
	r.ensureSpace(r.lineH * 5)
	r.setFont(headingSize)
	r.pdf.SetTextColor(31, 31, 29)
	r.pdf.SetXY(marginL, r.y)
	r.pdf.AddOutlineWithPosition(text)
	_ = r.cell(truncate(text, 40))
	r.y += r.lineH + r.headingGap
	r.setFont(bodySize)
}

func (r *runner) wrap(text string, left, size float64) []string {
	r.setFont(size)
	width := pageW - left - marginR
	widthOf := func(s string) float64 {
		w, err := r.pdf.MeasureTextWidth(s)
		if err != nil {
			// 测量失败时按字符估算宽度（CJK 一字宽，ASCII 0.55 字宽）。
			var est float64
			for _, rr := range s {
				if rr < 0x80 {
					est += size * 0.55
				} else {
					est += size
				}
			}
			return est
		}
		return w
	}
	return WrapCJK(text, width, widthOf)
}

func (r *runner) drawLine(text string, left, size float64) {
	r.ensureSpace(r.lineH)
	r.setFont(size)
	r.pdf.SetXY(left, r.y)
	_ = r.cell(text)
	r.y += r.lineH
}

func (r *runner) drawParagraph(text string) {
	for _, line := range r.wrap(text, marginL, bodySize) {
		r.drawLine(line, marginL, bodySize)
	}
	r.y += r.paraGap
}

// drawLead 用结论级字号写判断；行高随字号放大，避免上下行挤在一起。
func (r *runner) drawLead(text string, size float64) {
	lineH := size * 1.45
	for _, line := range r.wrap(text, marginL, size) {
		r.ensureSpace(lineH)
		r.setFont(size)
		r.pdf.SetXY(marginL, r.y)
		_ = r.cellSized(line, marginL, size, lineH)
		r.y += lineH
	}
	r.y += r.paraGap
}

// drawMetrics 把综合分和覆盖权重并排放在判断下方，保持同一阅读层级。
func (r *runner) drawMetrics(metrics []string) {
	if len(metrics) == 0 {
		return
	}
	const gap = 16.0
	lineH := metricSize * 1.5
	r.ensureSpace(lineH + 4)
	r.setFont(metricSize)
	first := metrics[0]
	firstWidth, _ := r.pdf.MeasureTextWidth(first)
	rest := ""
	if len(metrics) > 1 {
		rest = metrics[1]
		if len(metrics) > 2 {
			rest += "　·　" + strings.Join(metrics[2:], "　·　")
		}
	}
	restWidth, _ := r.pdf.MeasureTextWidth(rest)
	usable := pageW - marginL - marginR
	if rest == "" || firstWidth+gap+restWidth > usable {
		r.pdf.SetTextColor(31, 31, 29)
		r.pdf.SetXY(marginL, r.y)
		_ = r.cellSized(first, marginL, metricSize, lineH)
		r.y += lineH
		if rest != "" {
			r.pdf.SetTextColor(78, 78, 75)
			r.pdf.SetXY(marginL, r.y)
			_ = r.cellSized(rest, marginL, metricSize, lineH)
			r.y += lineH
		}
	} else {
		r.pdf.SetTextColor(31, 31, 29)
		r.pdf.SetXY(marginL, r.y)
		_ = r.cellSized(first, marginL, metricSize, lineH)
		r.pdf.SetTextColor(78, 78, 75)
		r.pdf.SetXY(pageW-marginR-restWidth, r.y)
		_ = r.cellSized(rest, pageW-marginR-restWidth, metricSize, lineH)
		r.y += lineH
	}
	r.pdf.SetTextColor(31, 31, 29)
	r.y += r.paraGap
}

const sectionLabelSpace = 28

// drawSectionLabel 用细分隔线和小字标出“依据 / 证据”，只做层级，不做装饰。
func (r *runner) drawSectionLabel(text string) {
	r.ensureSpace(sectionLabelSpace)
	r.pdf.SetStrokeColor(214, 214, 208)
	r.pdf.SetLineWidth(0.4)
	r.pdf.Line(marginL, r.y, pageW-marginR, r.y)
	r.y += 7
	r.setFont(labelSize)
	r.pdf.SetTextColor(78, 78, 75)
	r.pdf.SetXY(marginL, r.y)
	_ = r.cellSized(text, marginL, labelSize, 16)
	r.y += 16
	r.pdf.SetTextColor(31, 31, 29)
	r.setFont(bodySize)
}

// drawNextStep 把下一步写成独立一段，标签小、动作句大。
func (r *runner) drawNextStep(text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	r.y += 4
	r.ensureSpace(44)
	r.setFont(labelSize)
	r.pdf.SetTextColor(78, 78, 75)
	r.pdf.SetXY(marginL, r.y)
	_ = r.cellSized("下一步", marginL, labelSize, 16)
	r.y += 17
	r.pdf.SetTextColor(31, 31, 29)
	lineH := nextStepSize * 1.45
	for _, line := range r.wrap(text, marginL, nextStepSize) {
		r.setFont(nextStepSize)
		r.pdf.SetXY(marginL, r.y)
		_ = r.cellSized(line, marginL, nextStepSize, lineH)
		r.y += lineH
	}
	r.y += r.paraGap
}

func (r *runner) drawBullet(text string) {
	left := marginL + 12
	lines := r.wrap(text, left, bodySize)
	if len(lines) == 0 {
		return
	}
	r.ensureSpace(r.lineH)
	r.pdf.SetXY(marginL, r.y)
	_ = r.cell("•")
	for _, line := range lines {
		r.drawLine(line, left, bodySize)
	}
}

func (r *runner) drawEvidence(ev EvidenceRef, first bool) {
	titleLines := r.wrap(ev.Title, marginL, evidenceTitleSize)
	summaryLines := r.wrap(strings.TrimSpace(ev.Summary), marginL, bodySize)
	target, err := url.Parse(ev.URL)
	hasLink := err == nil && target.Hostname() != "" && (target.Scheme == "https" || target.Scheme == "http")
	meta := 0
	if hasLink || ev.CollectedAt != "" {
		meta = 1
	}
	need := float64(len(titleLines)+len(summaryLines)+meta) * r.lineH
	if first {
		need += sectionLabelSpace
	}
	r.ensureSpace(min(need, pageH-marginB-marginT))
	if first {
		r.drawSectionLabel("证据")
	}
	for _, line := range titleLines {
		r.drawLine(line, marginL, evidenceTitleSize)
	}
	for _, line := range summaryLines {
		r.drawLine(line, marginL, bodySize)
	}
	if meta == 0 {
		r.y += r.paraGap
		return
	}
	r.ensureSpace(r.lineH)
	r.setFont(sourceSize)
	left := marginL
	if ev.CollectedAt != "" {
		label := "采集于 " + ev.CollectedAt
		r.pdf.SetTextColor(78, 78, 75)
		r.pdf.SetXY(left, r.y)
		_ = r.cell(label)
		width, _ := r.pdf.MeasureTextWidth(label)
		left += width + 16
	}
	if hasLink {
		const label = "查看原文"
		r.pdf.SetTextColor(31, 31, 29)
		r.pdf.SetXY(left, r.y)
		_ = r.cell(label)
		width, _ := r.pdf.MeasureTextWidth(label)
		r.pdf.SetStrokeColor(90, 90, 86)
		r.pdf.SetLineWidth(0.5)
		r.pdf.Line(left, r.y+r.lineH-2, left+width, r.y+r.lineH-2)
		r.pdf.AddExternalLink(ev.URL, left, r.y, width, r.lineH)
	}
	r.pdf.SetTextColor(31, 31, 29)
	r.y += r.lineH + r.paraGap
}

// drawTable 画表格：表头 + 逐行；行高按最长单元格估算。
// 跨页时先在新页重画表头，避免出现"表头在页底、数据在下一页"。
func (r *runner) drawTable(t Table) {
	if len(t.Headers) == 0 {
		return
	}
	cols := len(t.Headers)
	total := pageW - marginL - marginR
	widths := TableColWidths(total, cols, t.Weights)
	r.setFont(bodySize)

	wrapCell := func(text string, width float64) []string {
		return WrapCJK(text, width, func(line string) float64 {
			measured, _ := r.pdf.MeasureTextWidth(line)
			return measured
		})
	}
	wrapRow := func(cells []string) ([][]string, int) {
		lines := make([][]string, min(len(cells), cols))
		n := 1
		for index := range lines {
			lines[index] = wrapCell(cells[index], widths[index]-8)
			n = max(n, len(lines[index]))
		}
		return lines, n
	}

	rowHeight := func(count int) float64 { return float64(count)*r.lineH + 8 }
	writeRow := func(cells [][]string, start, count int, header bool) {
		h := rowHeight(count)
		if header {
			// 表头：浅灰底，和正文区分。
			r.pdf.SetFillColor(241, 241, 236)
			r.pdf.Rectangle(marginL, r.y, pageW-marginR, r.y+h, "F", 0, 0)
		}
		x := marginL
		for i, cell := range cells {
			colW := widths[i]
			for lineIndex := start; lineIndex < min(start+count, len(cell)); lineIndex++ {
				line := cell[lineIndex]
				lineX := x + 4
				if i < len(t.Align) && t.Align[i] == "right" {
					lineWidth, _ := r.pdf.MeasureTextWidth(line)
					if lineWidth < colW-8 {
						lineX = x + colW - 4 - lineWidth
					}
				}
				r.pdf.SetXY(lineX, r.y+4+float64(lineIndex-start)*r.lineH)
				_ = r.pdf.Cell(&gopdf.Rect{W: colW - 8, H: r.lineH}, line)
			}
			x += colW
		}
		r.y += h
		r.setFont(bodySize)
	}

	header, headerCount := wrapRow(t.Headers)
	headerH := rowHeight(headerCount)
	pageLines := int((pageH - marginB - marginT - headerH - 8) / r.lineH)
	if pageLines < 1 {
		for _, cell := range t.Headers {
			for _, line := range r.wrap(cell, marginL, bodySize) {
				r.drawLine(line, marginL, bodySize)
			}
		}
		for _, row := range t.Rows {
			for _, cell := range row {
				for _, line := range r.wrap(cell, marginL, bodySize) {
					r.drawLine(line, marginL, bodySize)
				}
			}
		}
		return
	}
	if len(t.Rows) == 0 {
		r.ensureSpace(headerH)
		writeRow(header, 0, headerCount, true)
	}
	for i, row := range t.Rows {
		cells, count := wrapRow(row)
		if i == 0 {
			r.ensureSpace(headerH + rowHeight(min(count, pageLines)))
			writeRow(header, 0, headerCount, true)
		} else if r.y+rowHeight(min(count, pageLines)) > pageH-marginB {
			r.ensureSpace(rowHeight(min(count, pageLines)))
			writeRow(header, 0, headerCount, true)
		}
		for start := 0; start < count; {
			if start > 0 {
				r.drawFooter()
				r.addPage()
				writeRow(header, 0, headerCount, true)
			}
			available := int((pageH - marginB - r.y - 8) / r.lineH)
			fragment := min(count-start, max(1, available))
			writeRow(cells, start, fragment, false)
			start += fragment
		}
	}
	if t.Note != "" {
		r.y += 2
		lineH := sourceSize * 1.45
		for _, line := range r.wrap(t.Note, marginL, sourceSize) {
			r.ensureSpace(lineH)
			r.setFont(sourceSize)
			r.pdf.SetTextColor(78, 78, 75)
			r.pdf.SetXY(marginL, r.y)
			_ = r.cellSized(line, marginL, sourceSize, lineH)
			r.y += lineH
		}
		r.pdf.SetTextColor(31, 31, 29)
		r.setFont(bodySize)
	}
	r.y += r.paraGap
}

// TableColWidths 按权重把总宽度分给 cols 列；weights 为空或长度不符时等宽。
// 纯函数，便于断言"列宽之和等于总宽、权重为 0/负时仍得到正宽度"。
func TableColWidths(total float64, cols int, weights []float64) []float64 {
	if cols <= 0 {
		return nil
	}
	w := make([]float64, cols)
	if len(weights) != cols {
		for i := range w {
			w[i] = total / float64(cols)
		}
		return w
	}
	sum := 0.0
	for i, v := range weights {
		if v <= 0 {
			v = 1
		}
		w[i] = v
		sum += v
	}
	if sum <= 0 {
		for i := range w {
			w[i] = total / float64(cols)
		}
		return w
	}
	for i := range w {
		w[i] = total * w[i] / sum
	}
	return w
}

func truncate(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	return string(runes[:maxRunes-1]) + "…"
}

// substituteMissing 把子集外字符替换为 □ 并统计次数。
// 空白与控制字符不替换（PDF 排版需要它们）。
func substituteMissing(doc Document) (Document, map[rune]int) {
	allowed := make(map[rune]bool, len(subsetChars))
	for _, rr := range subsetChars {
		allowed[rr] = true
	}
	missing := make(map[rune]int)
	subst := func(s string) string {
		var b strings.Builder
		for _, rr := range s {
			if rr < 0x20 || rr == '\n' || rr == '\r' || rr == '\t' {
				b.WriteRune(rr)
				continue
			}
			if allowed[rr] {
				b.WriteRune(rr)
				continue
			}
			b.WriteRune('□')
			missing[rr]++
		}
		return b.String()
	}

	doc.Title = subst(doc.Title)
	doc.Meta.Keyword = subst(doc.Meta.Keyword)
	doc.Meta.Market = subst(doc.Meta.Market)
	doc.Meta.Source = subst(doc.Meta.Source)
	doc.Meta.SnapshotAt = subst(doc.Meta.SnapshotAt)
	for i := range doc.Sections {
		s := &doc.Sections[i]
		s.Heading = subst(s.Heading)
		s.Lead = subst(s.Lead)
		s.NextStep = subst(s.NextStep)
		for j := range s.Bullets {
			s.Bullets[j] = subst(s.Bullets[j])
		}
		if s.Chart != nil {
			s.Chart.Title = subst(s.Chart.Title)
			for j := range s.Chart.Labels {
				s.Chart.Labels[j] = subst(s.Chart.Labels[j])
			}
		}
		if s.Table != nil {
			for j := range s.Table.Headers {
				s.Table.Headers[j] = subst(s.Table.Headers[j])
			}
			for j := range s.Table.Rows {
				for k := range s.Table.Rows[j] {
					s.Table.Rows[j][k] = subst(s.Table.Rows[j][k])
				}
			}
		}
		for j := range s.Evidence {
			s.Evidence[j].Title = subst(s.Evidence[j].Title)
			s.Evidence[j].Summary = subst(s.Evidence[j].Summary)
			s.Evidence[j].CollectedAt = subst(s.Evidence[j].CollectedAt)
		}
	}
	return doc, missing
}

// MissingRunesSorted 供测试与诊断使用：按字符码点稳定排序。
func MissingRunesSorted(m map[rune]int) []rune {
	out := make([]rune, 0, len(m))
	for rr := range m {
		out = append(out, rr)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
