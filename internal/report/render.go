package report

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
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

	pageW = 595.0 // A4 pt
	pageH = 842.0

	marginL = 51.0 // 18mm ≈ 51pt
	marginR = 51.0
	marginT = 60.0
	marginB = 56.0

	bodySize = 10.5
	lineH    = 16.0
	paraGap  = 8.0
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
}

// Render 把 Document 渲染为 PDF 字节。
//
// 可复现性：渲染器不读时钟；生成时间完全来自 doc.Meta.GeneratedAt。
// 同一 Document 渲染两次，除注入的时间戳外字节一致。
func Render(doc Document) (RenderResult, error) {
	var out RenderResult
	if err := validate(doc); err != nil {
		return out, err
	}

	// 缺字兜底：先把整份文档的句子替换掉，统计缺字。
	cleaned, missing := substituteMissing(doc)
	out.MissingRunes = missing
	for _, n := range missing {
		out.MissingCount += n
	}

	pdf := new(gopdf.GoPdf)
	pdf.Start(gopdf.Config{PageSize: *gopdf.PageSizeA4})
	// PDF 元数据：分享给客户时浏览器标签与属性里显示的是真实报告名。
	// 时间取自注入的 GeneratedAt，不读时钟，保证可复现。
	createdAt, _ := time.Parse(time.RFC3339, cleaned.Meta.GeneratedAt)
	pdf.SetInfo(gopdf.PdfInfo{
		Title:        cleaned.Title,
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

	r := &runner{pdf: pdf, doc: cleaned}
	r.addPage() // 首页（页眉在 addPage 里画）

	// 封面区：标题 + 元信息（页眉只留品类 + 日期，符合砍单后的朴素版式）。
	r.drawCover()

	for _, sec := range cleaned.Sections {
		need := lineH * 4
		if sec.Chart != nil && sec.Key != "supply" {
			need += chartH // 标题与图尽量同页，避免图被推到下一页
		}
		r.ensureSpace(need)
		r.drawHeading(sec.Heading)
		if sec.Lead != "" {
			r.drawParagraph(sec.Lead)
		}
		for _, b := range sec.Bullets {
			r.drawBullet(b)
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
		for _, ev := range sec.Evidence {
			r.drawEvidence(ev)
		}
		if r.y > marginB+lineH {
			r.y += paraGap
		}
	}

	// 缺字告警（issue #7 要求文档末尾输出）。
	if out.MissingCount > 0 {
		r.ensureSpace(lineH * 2)
		r.drawParagraphPlain(fmt.Sprintf("⚠ 有 %d 个字符未在当前字体子集中渲染，已显示为 □。", out.MissingCount))
	}

	r.drawFooter() // 最后一页页脚

	var buf bytes.Buffer
	if _, err := pdf.WriteTo(&buf); err != nil {
		return out, fmt.Errorf("生成 PDF 失败：%w", err)
	}
	out.PDF = buf.Bytes()
	out.Pages = r.pages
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
}

// addPage 开新页并画页眉。gopdf 的 Start() 不隐式建首页，必须显式 AddPage()；
// 漏掉这一步时写文本会解引用空 content 而 panic（实测所有字体都崩）。
func (r *runner) addPage() {
	r.pdf.AddPage()
	r.pages++
	// 页眉：小字 + 细线，不用深色色带。
	r.pdf.SetTextColor(138, 138, 131)
	r.pdf.SetXY(marginL, 24)
	_ = r.pdf.SetFontSize(8)
	_ = r.cell(truncate(fmt.Sprintf("%s · %s", r.doc.Title, r.doc.Meta.SnapshotAt), 60))
	r.pdf.SetStrokeColor(230, 230, 225)
	r.pdf.SetLineWidth(0.4)
	r.pdf.Line(marginL, 38, pageW-marginR, 38)
	r.pdf.SetTextColor(31, 31, 29)
	_ = r.pdf.SetFontSize(bodySize)
	r.y = marginT
}

// drawFooter 在当前页底部写页码。调用时机：换页前与全文收尾，均对应当前 r.pages。
func (r *runner) drawFooter() {
	// 页脚：细分隔线 + 灰色说明文字。
	r.pdf.SetStrokeColor(230, 230, 225)
	r.pdf.SetLineWidth(0.5)
	r.pdf.Line(marginL, pageH-32, pageW-marginR, pageH-32)
	r.pdf.SetTextColor(138, 138, 131)
	r.pdf.SetXY(marginL, pageH-26)
	_ = r.pdf.SetFontSize(8)
	_ = r.cell(fmt.Sprintf("知海选品雷达 · 数据快照 %s · 第 %d 页", r.doc.Meta.SnapshotAt, r.pages))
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
	return r.pdf.Cell(&gopdf.Rect{W: pageW - marginL - marginR, H: lineH}, text)
}

// drawCover 画封面：左对齐标题 + 细线 + 元信息 + 轻目录。
// 不用深色大块和四宫格——那是演示模板的写法，不是商业报告。
func (r *runner) drawCover() {
	// 标题
	r.pdf.SetTextColor(31, 31, 29)
	r.setFont(24)
	r.pdf.SetXY(marginL, r.y+20)
	_ = r.cell(truncate(r.doc.Title, 30))

	// 副标题
	r.setFont(10.5)
	r.pdf.SetTextColor(107, 107, 102)
	r.pdf.SetXY(marginL, r.y+56)
	_ = r.cell("出海选品调研")

	// 分隔细线
	r.pdf.SetStrokeColor(31, 31, 29)
	r.pdf.SetLineWidth(0.8)
	r.pdf.Line(marginL, r.y+80, pageW-marginR, r.y+80)

	// 元信息两行
	r.setFont(9)
	r.pdf.SetTextColor(107, 107, 102)
	y := r.y + 94
	line1 := "关键词：" + r.doc.Meta.Keyword
	if r.doc.Meta.Market != "" {
		line1 += "    目标市场：" + r.doc.Meta.Market
	}
	r.pdf.SetXY(marginL, y)
	_ = r.cell(truncate(line1, 60))
	y += 14
	line2 := "数据快照：" + r.doc.Meta.SnapshotAt
	if r.doc.Meta.Source != "" {
		line2 += "    来源：" + r.doc.Meta.Source
	}
	r.pdf.SetXY(marginL, y)
	_ = r.cell(truncate(line2, 60))

	// 轻目录：两列，小字，不叫"目录"叫"本报告包含"
	y += 44
	r.setFont(8.5)
	r.pdf.SetTextColor(138, 138, 131)
	r.pdf.SetXY(marginL, y)
	_ = r.cell("本报告包含")
	y += 14
	r.pdf.SetTextColor(90, 90, 86)
	colW := (pageW - marginL - marginR) / 2
	half := (len(r.doc.Sections) + 1) / 2
	for i, sec := range r.doc.Sections {
		col := 0
		row := i
		if i >= half {
			col = 1
			row = i - half
		}
		r.pdf.SetXY(marginL+float64(col)*colW, y+float64(row)*13)
		_ = r.cell(truncate(sec.Heading, 16))
	}
	r.pdf.SetTextColor(31, 31, 29)
	r.y = y + float64(half)*13 + 16
	r.setFont(bodySize)
}

func (r *runner) drawHeading(text string) {
	// 章节之间留白，并避免标题单独落在页底。
	r.y += 6
	r.ensureSpace(lineH * 5)
	r.setFont(15)
	r.pdf.SetTextColor(31, 31, 29)
	r.pdf.SetXY(marginL, r.y)
	_ = r.cell(truncate(text, 40))
	r.y += lineH + 3
	// 标题下的一条细线，比竖色条克制。
	r.pdf.SetStrokeColor(210, 210, 204)
	r.pdf.SetLineWidth(0.5)
	r.pdf.Line(marginL, r.y, pageW-marginR, r.y)
	r.y += 8
	r.setFont(bodySize)
}

func (r *runner) drawParagraph(text string) {
	r.setFont(bodySize)
	width := pageW - marginL - marginR
	widthOf := func(s string) float64 {
		w, err := r.pdf.MeasureTextWidth(s)
		if err != nil {
			// 测量失败时按字符估算宽度（CJK 一字宽，ASCII 0.55 字宽）。
			var est float64
			for _, rr := range s {
				if rr < 0x80 {
					est += bodySize * 0.55
				} else {
					est += bodySize
				}
			}
			return est
		}
		return w
	}
	lines := WrapCJK(text, width, widthOf)
	for _, line := range lines {
		r.ensureSpace(lineH)
		r.pdf.SetXY(marginL, r.y)
		_ = r.cell(line)
		r.y += lineH
	}
	r.y += paraGap
}

func (r *runner) drawParagraphPlain(text string) {
	r.drawParagraph(text)
}

func (r *runner) drawBullet(text string) {
	r.ensureSpace(lineH)
	r.setFont(bodySize)
	r.pdf.SetXY(marginL, r.y)
	_ = r.cell("• " + truncate(text, 80))
	r.y += lineH
}

func (r *runner) drawEvidence(ev EvidenceRef) {
	r.ensureSpace(lineH * 2)
	r.setFont(9)
	r.pdf.SetXY(marginL+8, r.y)
	label := ev.Title
	if ev.CollectedAt != "" {
		label += "（采集于 " + ev.CollectedAt + "）"
	}
	// 证据行用项目符号而非间隔号「·」：后者在中文排版里不应出现在行首。
	_ = r.cell("• " + truncate(label, 70))
	r.y += lineH * 0.8

	// 摘要：只摘两句，给读者判断依据，不让他点链接才知道说了什么。
	if summary := strings.TrimSpace(ev.Summary); summary != "" {
		width := pageW - marginL - marginR - 16
		widthOf := func(t string) float64 {
			if w, err := r.pdf.MeasureTextWidth(t); err == nil {
				return w
			}
			return float64(len([]rune(t))) * 8.5
		}
		r.setFont(8.5)
		r.pdf.SetTextColor(107, 107, 102)
		lines := WrapCJK(summary, width, widthOf)
		if len(lines) > 2 {
			lines = lines[:2]
		}
		for _, line := range lines {
			r.ensureSpace(13)
			r.pdf.SetXY(marginL+16, r.y)
			_ = r.cell(line)
			r.y += 13
		}
		r.pdf.SetTextColor(31, 31, 29)
	}

	if ev.URL != "" {
		r.setFont(8)
		r.pdf.SetXY(marginL+16, r.y)
		_ = r.cell(truncate(ev.URL, 78))
		r.y += lineH * 0.7
	}
	r.setFont(bodySize)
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

	rowH := func(cells []string) float64 {
		n := 1
		for i, c := range cells {
			w := total / float64(cols)
			if i < len(widths) {
				w = widths[i]
			}
			if v := estimateLines(c, w-8, bodySize); v > n {
				n = v
			}
		}
		return float64(n)*lineH + 4
	}

	writeRow := func(cells []string, header bool) {
		h := rowH(cells)
		if header {
			// 表头：浅灰底，和正文区分。
			r.pdf.SetFillColor(241, 241, 236)
			r.pdf.Rectangle(marginL, r.y, pageW-marginR, r.y+h, "F", 0, 0)
			r.setFont(10)
		}
		x := marginL
		for i, c := range cells {
			colW := total / float64(cols)
			if i < len(widths) {
				colW = widths[i]
			}
			// 单元格宽度受限：按列宽限制字符数，避免长文本溢出到页边。
			maxRunes := int((colW - 10) / (bodySize * 0.62))
			if maxRunes < 4 {
				maxRunes = 4
			}
			r.pdf.SetXY(x+4, r.y+4)
			_ = r.pdf.Cell(&gopdf.Rect{W: colW - 8, H: lineH}, truncate(c, maxRunes))
			x += colW
		}
		r.y += h
		r.setFont(bodySize)
	}

	headerH := rowH(t.Headers)
	firstRowH := 0.0
	if len(t.Rows) > 0 {
		firstRowH = rowH(t.Rows[0])
	}
	// 表头和第一行至少同页，避免表头孤零零留在页底。
	r.ensureSpace(headerH + firstRowH)
	writeRow(t.Headers, true)
	for _, row := range t.Rows {
		if r.y+rowH(row) > pageH-marginB {
			r.drawFooter()
			r.addPage()
			writeRow(t.Headers, true)
		}
		writeRow(row, false)
	}
	r.y += paraGap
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

// estimateLines 按字符宽度估算换行数（中文按 1 个字宽，ASCII 按 0.55）。
// gopdf 的 MultiCell 内部按字符宽度断行，这里只需要近似值来推进 y。
func estimateLines(text string, width float64, fontSize float64) int {
	if width <= 0 {
		return 1
	}
	unit := fontSize * 0.55
	perLine := int(width / unit)
	if perLine < 8 {
		perLine = 8
	}
	lines := 1
	col := 0
	for _, rr := range text {
		if rr == '\n' {
			lines++
			col = 0
			continue
		}
		w := 1.0
		if rr < 0x80 {
			w = 0.55
		}
		col += int(w * 10)
		if col >= perLine*10 {
			lines++
			col = 0
		}
	}
	return lines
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
			s.Evidence[j].URL = subst(s.Evidence[j].URL)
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
