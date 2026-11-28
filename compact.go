package main

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// 样式 1：照搬 singbox-multiport-gui 节点列表「出口测试」单元格（src/ui.cpp drawProbeCell）。
//
//	第一行：国旗  出口 IP（绿色等宽）  延迟徽标（<180ms 绿 / <400ms 黄 / 其余红）
//	第二行：住宅IP / 机房IP 标签 · 原生 / 广播 标签 · 「纯净7」风险胶囊
//	两行各自居中；没有国旗图片时，国旗位置换成蓝色国家代码徽标（和原项目一致）。
//
// 配色取自原项目默认主题 graphite，标签背景按原项目的透明度叠在 surfaceBg 上算出实色。
const (
	gOk      = "#3CD081"
	gWarn    = "#F6B944"
	gErr     = "#F86B7D"
	gAccent  = "#5AA7FF"
	gSurface = "#1E2128"
)

// flagMode：国旗怎么显示
type flagMode int

const (
	flagNone  flagMode = iota // 不显示
	flagCode                  // 国家代码徽标（原项目没有国旗图时的样子）
	flagEmoji                 // 国旗 emoji
	flagImage                 // Sixel 图片，先占 2 格，输出文字后再画上去
)

const flagCells = 2 // 国旗占的字符格数

func parseHex(h string) color.RGBA {
	v, _ := strconv.ParseUint(strings.TrimPrefix(h, "#"), 16, 32)
	return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
}

// blend 把颜色按 alpha 叠在 surfaceBg 上，得到实色（终端没有半透明）
func blend(fg string, alpha float64) string {
	f, b := parseHex(fg), parseHex(gSurface)
	mix := func(x, y uint8) uint8 { return uint8(float64(x)*alpha + float64(y)*(1-alpha) + 0.5) }
	return fmt.Sprintf("#%02X%02X%02X", mix(f.R, b.R), mix(f.G, b.G), mix(f.B, b.B))
}

// chip 画一个标签：彩色文字 + 淡色底，两侧各留一格。
// 16 色终端调不出淡色底，只上文字颜色；不上色时用方括号。
func chip(text, col string, alpha float64, bold bool) string {
	switch lipgloss.ColorProfile() {
	case termenv.Ascii:
		return "[" + text + "]"
	case termenv.ANSI:
		return lipgloss.NewStyle().Foreground(lipgloss.Color(col)).Bold(bold).Render(text)
	}
	bg := blend(col, alpha)
	return lipgloss.NewStyle().
		Foreground(lipgloss.Color(col)).
		// 256 色里没有合适的深色调，自动换算会变成很重的青绿色，改用亮度相近的中性灰
		Background(lipgloss.CompleteColor{TrueColor: bg, ANSI256: grayIndex(bg)}).
		Bold(bold).Padding(0, 1).Render(text)
}

// grayIndex 返回 256 色灰阶（232-255）里亮度最接近的一级
func grayIndex(hex string) string {
	c := parseHex(hex)
	lum := (int(c.R)*299 + int(c.G)*587 + int(c.B)*114) / 1000
	i := max(0, min(23, (lum-8+5)/10))
	return strconv.Itoa(232 + i)
}

// chipSep 是标签之间的间隔：没有底色时多空一格，不然看不出分隔
func chipSep() string {
	if p := lipgloss.ColorProfile(); p == termenv.ANSI || p == termenv.Ascii {
		return "  "
	}
	return " "
}

func latencyColorGUI(ms int) string {
	switch {
	case ms < 180:
		return gOk
	case ms < 400:
		return gWarn
	default:
		return gErr
	}
}

func fraudColorGUI(score int) (string, string) {
	switch {
	case score <= 20:
		return "纯净", gOk
	case score <= 50:
		return "一般", gWarn
	default:
		return "较差", gErr
	}
}

// compactBlock 是样式 1 的排版结果。flagCol 是国旗占位在第一行的显示列（0 起），没有占位时为 -1。
type compactBlock struct {
	lines   []string
	flagCol int
}

func renderCompact(r *Result, latErr error, mode flagMode) compactBlock {
	indent := "  "
	if !r.OK() {
		msg := strings.Join(r.Errors, "；")
		if msg == "" {
			msg = "查询失败"
		}
		return compactBlock{lines: []string{indent + chip(msg, gErr, 0.13, false)}, flagCol: -1}
	}

	cc := strings.ToUpper(r.CountryCode)
	if len(cc) != 2 {
		cc = ""
	}
	var first []string
	flagIdx := -1 // first 里国旗占位的位置
	switch {
	case cc == "":
	case mode == flagImage:
		flagIdx = len(first)
		first = append(first, strings.Repeat(" ", flagCells))
	case mode == flagEmoji:
		first = append(first, emojiFlag(cc))
	case mode == flagCode:
		first = append(first, chip(cc, gAccent, 0.23, true))
	}
	ipStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(gOk))
	first = append(first, ipStyle.Render(r.IP))
	if r.LatencyMs != nil {
		ms := *r.LatencyMs
		first = append(first, chip(fmt.Sprintf("%dms", ms), latencyColorGUI(ms), 0.10, true))
	} else {
		msg := "延迟失败"
		if latErr != nil {
			msg += "：" + latErr.Error()
		}
		first = append(first, chip(msg, gErr, 0.13, false))
	}

	var second []string
	if r.Residential != nil {
		if *r.Residential {
			second = append(second, chip("住宅IP", gOk, 0.11, true))
		} else {
			second = append(second, chip("机房IP", gWarn, 0.11, true))
		}
	}
	if r.Broadcast != nil {
		if *r.Broadcast {
			second = append(second, chip("广播", gWarn, 0.11, true))
		} else {
			second = append(second, chip("原生", gOk, 0.11, true))
		}
	}
	if r.FraudScore != nil {
		lvl, col := fraudColorGUI(*r.FraudScore)
		second = append(second, chip(fmt.Sprintf("%s%d", lvl, *r.FraudScore), col, 0.22, true))
	}

	line1 := strings.Join(first, chipSep())
	line2 := strings.Join(second, chipSep())
	w1, w2 := lipgloss.Width(line1), lipgloss.Width(line2)
	width := max(w1, w2)
	pad1 := (width - w1) / 2
	pad2 := (width - w2) / 2

	blk := compactBlock{flagCol: -1}
	blk.lines = append(blk.lines, indent+strings.Repeat(" ", pad1)+line1)
	if flagIdx >= 0 {
		blk.flagCol = len(indent) + pad1 // 国旗总是第一项
	}
	if line2 != "" {
		blk.lines = append(blk.lines, indent+strings.Repeat(" ", pad2)+line2)
	}
	return blk
}

// flagSixel 生成放在 flagCells 个字符格里的国旗 Sixel：宽度约占满两格，4:3，垂直居中。
// cellW/cellH 查不到时按 10x20（VT340 和 Windows Terminal 的 Sixel 虚拟字符格）。
func flagSixel(code string, cellW, cellH int) string {
	src := lookupFlag(code)
	if src == nil {
		return ""
	}
	if cellW <= 0 || cellH <= 0 {
		cellW, cellH = 10, 20
	}
	boxW := cellW * flagCells
	w := boxW - max(2, cellW/4) // 右边留一点空，和后面的 IP 隔开
	h := w * 3 / 4
	if maxH := cellH * 3 / 4; h > maxH {
		h = maxH
		w = h * 4 / 3
	}
	img := scaleImage(src, w, h)
	// 上方补透明行，让国旗在字符格里垂直居中
	padTop := (cellH - h) / 2
	canvas := newTransparent(boxW, padTop+h)
	off := (boxW - w) / 2
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			canvas.SetRGBA(off+x, padTop+y, img.RGBAAt(x, y))
		}
	}
	return encodeSixel(canvas)
}

// printCompact 输出样式 1；mode 为 flagImage 时，文字输出完后回到国旗占位处画 Sixel。
// 先输出文字再回头画，保证画图时下方已有内容、不会触发滚屏，光标位置也就可靠。
func printCompact(blk compactBlock, sixel string) {
	for _, l := range blk.lines {
		fmt.Println(l)
	}
	if sixel == "" || blk.flagCol < 0 {
		return
	}
	up := len(blk.lines)
	var s strings.Builder
	s.WriteString("\x1b7")            // 保存光标
	fmt.Fprintf(&s, "\x1b[%dA\r", up) // 回到第一行行首
	if blk.flagCol > 0 {
		fmt.Fprintf(&s, "\x1b[%dC", blk.flagCol) // 右移到占位处
	}
	s.WriteString(sixel)
	s.WriteString("\x1b8") // 恢复光标
	fmt.Print(s.String())
}
