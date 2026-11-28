package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// 配色：每种颜色分别给出真彩色、256 色、16 色下的取值，终端能力不同也不会降级成刺眼的颜色。
// 数值文字不设颜色，用终端默认前景色，深浅背景都清楚。
var (
	cBorder = lipgloss.CompleteColor{TrueColor: "#5f6b7a", ANSI256: "243", ANSI: "8"}
	cTitle  = lipgloss.CompleteColor{TrueColor: "#61afef", ANSI256: "75", ANSI: "6"}
	cLabel  = lipgloss.CompleteColor{TrueColor: "#8b95a3", ANSI256: "246", ANSI: "8"}
	cDim    = lipgloss.CompleteColor{TrueColor: "#6b7280", ANSI256: "242", ANSI: "8"}
	cGood   = lipgloss.CompleteColor{TrueColor: "#3fb950", ANSI256: "77", ANSI: "2"}
	cWarn   = lipgloss.CompleteColor{TrueColor: "#d29922", ANSI256: "178", ANSI: "3"}
	cBad    = lipgloss.CompleteColor{TrueColor: "#f85149", ANSI256: "203", ANSI: "1"}
	cTrack  = lipgloss.CompleteColor{TrueColor: "#3a4250", ANSI256: "238", ANSI: "8"}

	sBorder = lipgloss.NewStyle().Foreground(cBorder)
	sTitle  = lipgloss.NewStyle().Foreground(cTitle).Bold(true)
	sLabel  = lipgloss.NewStyle().Foreground(cLabel)
	sDim    = lipgloss.NewStyle().Foreground(cDim)
	sGood   = lipgloss.NewStyle().Foreground(cGood)
	sWarn   = lipgloss.NewStyle().Foreground(cWarn)
	sBad    = lipgloss.NewStyle().Foreground(cBad)
	sValue  = lipgloss.NewStyle()
	sStrong = lipgloss.NewStyle().Bold(true)
	sTrack  = lipgloss.NewStyle().Foreground(cTrack)
)

const barCells = 20

type row struct{ label, value string }

// riskLevel：分数越低越干净
func riskLevel(score int) (string, lipgloss.Style) {
	switch {
	case score <= 20:
		return "纯净", sGood
	case score <= 50:
		return "一般", sWarn
	default:
		return "较差", sBad
	}
}

func latencyStyle(ms int) lipgloss.Style {
	switch {
	case ms < 150:
		return sGood
	case ms < 300:
		return sWarn
	default:
		return sBad
	}
}

func riskBar(score int) string {
	filled := (score*barCells + 50) / 100
	if score > 0 && filled == 0 {
		filled = 1
	}
	_, st := riskLevel(score)
	return st.Render(strings.Repeat("█", filled)) + sTrack.Render(strings.Repeat("░", barCells-filled))
}

func missing(note string) string {
	return sDim.Render("—  " + note)
}

func joinNonEmpty(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}

func location(r *Result) string {
	cc := ""
	if r.CountryCode != "" {
		cc = sStrong.Render(r.CountryCode) + " "
	}
	rest := joinNonEmpty(sDim.Render(" · "), sValue.Render(r.Country), sValue.Render(r.Region), sValue.Render(r.City))
	if r.Region == r.City { // 有的接口城市和地区同名，避免重复
		rest = joinNonEmpty(sDim.Render(" · "), sValue.Render(r.Country), sValue.Render(r.City))
	}
	return cc + rest
}

func network(r *Result) string {
	asn := ""
	if r.ASN > 0 {
		asn = sStrong.Render(fmt.Sprintf("AS%d", r.ASN))
	}
	return joinNonEmpty(sDim.Render(" · "), asn, sValue.Render(r.Org))
}

func ipType(r *Result) string {
	var parts []string
	if r.Residential != nil {
		if *r.Residential {
			parts = append(parts, sGood.Render("住宅"))
		} else {
			parts = append(parts, sWarn.Render("机房"))
		}
	}
	if r.Broadcast != nil {
		if *r.Broadcast {
			parts = append(parts, sWarn.Render("广播"))
		} else {
			parts = append(parts, sGood.Render("原生"))
		}
	}
	if len(parts) == 0 {
		return missing("数据源未提供")
	}
	s := strings.Join(parts, sDim.Render(" · "))
	if r.Broadcast == nil {
		s += sDim.Render("   原生/广播：备用接口无此数据")
	}
	return s
}

func risk(r *Result) string {
	if r.FraudScore == nil {
		return missing("备用接口无此数据")
	}
	s := *r.FraudScore
	level, st := riskLevel(s)
	return st.Bold(true).Render(fmt.Sprintf("%-3d", s)) + " " + riskBar(s) + "  " + st.Render(level)
}

func latency(r *Result, latErr error) string {
	if r.LatencyMs == nil {
		msg := "测量失败"
		if latErr != nil {
			msg += "：" + latErr.Error()
		}
		return sBad.Render(msg)
	}
	ms := *r.LatencyMs
	return latencyStyle(ms).Bold(true).Render(fmt.Sprintf("%dms", ms)) + sDim.Render("  真连接 · generate_204")
}

// renderCard 画彩色卡片
func renderCard(r *Result, latErr error) string {
	var rows []row
	title := "出口 IP"
	titleStyle := sTitle
	if r.OK() {
		rows = []row{
			{"IP", sStrong.Render(r.IP)},
			{"位置", location(r)},
			{"网络", network(r)},
			{"类型", ipType(r)},
			{"风险", risk(r)},
			{"延迟", latency(r, latErr)},
		}
	} else {
		title = "出口 IP · 查询失败"
		titleStyle = sBad.Bold(true)
		for _, e := range r.Errors {
			name, msg, ok := strings.Cut(e, ": ")
			if !ok {
				name, msg = "错误", e
			}
			rows = append(rows, row{name, sBad.Render(msg)})
		}
		rows = append(rows, row{"延迟", latency(r, latErr)})
	}
	if r.Proxy != "" {
		rows = append(rows, row{"代理", sDim.Render(r.Proxy)})
	}

	footer := ""
	switch r.Source {
	case "ippure":
		footer = "IPPure"
	case "ip-api":
		footer = "ip-api（IPPure 不可用）"
	}
	return drawBox(titleStyle.Render(title), sDim.Render(footer), rows)
}

// drawBox 自己画圆角边框，标题嵌在上边框、数据源嵌在下边框
func drawBox(title, footer string, rows []row) string {
	labelW := 0
	for _, rw := range rows {
		labelW = max(labelW, lipgloss.Width(rw.label))
	}
	lines := make([]string, len(rows))
	inner := 0
	for i, rw := range rows {
		lbl := sLabel.Render(rw.label) + strings.Repeat(" ", labelW-lipgloss.Width(rw.label))
		lines[i] = lbl + "   " + rw.value
		inner = max(inner, lipgloss.Width(lines[i]))
	}
	// 上边框：╭─ 标题 ───╮；下边框：╰─── 来源 ─╯
	inner = max(inner, lipgloss.Width(title)+4, lipgloss.Width(footer)+4, 36)
	width := inner + 2 // 左右各留一格

	var b strings.Builder
	top := sBorder.Render("╭─ ") + title + sBorder.Render(" "+strings.Repeat("─", width-lipgloss.Width(title)-3)+"╮")
	b.WriteString(top + "\n")
	side := sBorder.Render("│")
	for _, l := range lines {
		b.WriteString(side + " " + l + strings.Repeat(" ", inner-lipgloss.Width(l)) + " " + side + "\n")
	}
	if footer == "" {
		b.WriteString(sBorder.Render("╰" + strings.Repeat("─", width) + "╯"))
	} else {
		b.WriteString(sBorder.Render("╰"+strings.Repeat("─", width-lipgloss.Width(footer)-3)+" ") + footer + sBorder.Render(" ─╯"))
	}
	return b.String()
}

// renderLine 单行输出
func renderLine(r *Result, latErr error) string {
	if !r.OK() {
		return sBad.Render("出口 查询失败：" + strings.Join(r.Errors, "；"))
	}
	parts := []string{sLabel.Render("出口"), sStrong.Render(r.IP)}
	if loc := joinNonEmpty(" ", r.CountryCode, r.City); loc != "" {
		parts = append(parts, sValue.Render(loc))
	}
	if r.Residential != nil {
		if *r.Residential {
			parts = append(parts, sGood.Render("住宅"))
		} else {
			parts = append(parts, sWarn.Render("机房"))
		}
	}
	if r.Broadcast != nil {
		if *r.Broadcast {
			parts = append(parts, sWarn.Render("广播"))
		} else {
			parts = append(parts, sGood.Render("原生"))
		}
	}
	if r.FraudScore != nil {
		_, st := riskLevel(*r.FraudScore)
		parts = append(parts, st.Render(fmt.Sprintf("风险%d", *r.FraudScore)))
	}
	if r.LatencyMs != nil {
		parts = append(parts, latencyStyle(*r.LatencyMs).Render(fmt.Sprintf("%dms", *r.LatencyMs)))
	} else {
		parts = append(parts, sBad.Render("延迟失败"))
	}
	return strings.Join(parts, "  ")
}
