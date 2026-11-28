package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

const ipPureSample = `{
  "ip": "203.0.113.7", "asn": 64500, "asOrganization": "Example Networks",
  "country": "United States", "countryCode": "US", "region": "California", "city": "Los Angeles",
  "fraudScore": 7, "isResidential": true, "isBroadcast": false
}`

const ipAPISample = `{
  "status": "success", "country": "Japan", "countryCode": "JP", "regionName": "Tokyo",
  "city": "Tokyo", "isp": "Amazon.com", "as": "AS16509 Amazon.com, Inc.", "hosting": true,
  "query": "13.112.0.1"
}`

func TestIPPureApply(t *testing.T) {
	var p ipPureResp
	if err := json.Unmarshal([]byte(ipPureSample), &p); err != nil {
		t.Fatal(err)
	}
	var r Result
	if err := p.apply(&r); err != nil {
		t.Fatal(err)
	}
	if r.IP != "203.0.113.7" || r.ASN != 64500 || r.CountryCode != "US" || r.City != "Los Angeles" || r.Source != "ippure" {
		t.Fatalf("字段不对：%+v", r)
	}
	if r.Residential == nil || !*r.Residential || r.Broadcast == nil || *r.Broadcast ||
		r.FraudScore == nil || *r.FraudScore != 7 {
		t.Fatalf("质量字段不对：%+v", r)
	}
}

func TestIPAPIApply(t *testing.T) {
	var p ipAPIResp
	if err := json.Unmarshal([]byte(ipAPISample), &p); err != nil {
		t.Fatal(err)
	}
	var r Result
	if err := p.apply(&r); err != nil {
		t.Fatal(err)
	}
	if r.IP != "13.112.0.1" || r.ASN != 16509 || r.Org != "Amazon.com" || r.Source != "ip-api" {
		t.Fatalf("字段不对：%+v", r)
	}
	if r.Residential == nil || *r.Residential {
		t.Fatal("hosting=true 应判为机房")
	}
	if r.Broadcast != nil || r.FraudScore != nil {
		t.Fatal("ip-api 不应有原生/广播和风险分")
	}
}

func TestIPAPIFail(t *testing.T) {
	p := ipAPIResp{Status: "fail", Message: "reserved range"}
	var r Result
	if err := p.apply(&r); err == nil || err.Error() != "reserved range" {
		t.Fatalf("应返回 reserved range，得到 %v", err)
	}
}

func TestParseProxy(t *testing.T) {
	for in, ok := range map[string]bool{
		"socks5://127.0.0.1:1080": true, "127.0.0.1:8080": true, "http://u:p@h:1": true,
		"ftp://x:1": false, "socks5://": false,
	} {
		if _, err := parseProxy(in); (err == nil) != ok {
			t.Errorf("parseProxy(%q) err=%v", in, err)
		}
	}
	u, _ := parseProxy("http://user:secret@h:1")
	if s := redact(u); strings.Contains(s, "secret") {
		t.Errorf("密码没有隐去：%s", s)
	}
}

// 卡片每一行的显示宽度必须一致，否则右边框会错位
func assertAligned(t *testing.T, card string) {
	t.Helper()
	lines := strings.Split(card, "\n")
	w := lipgloss.Width(lines[0])
	for i, l := range lines {
		if lipgloss.Width(l) != w {
			t.Fatalf("第 %d 行宽度 %d，应为 %d：\n%s", i+1, lipgloss.Width(l), w, card)
		}
	}
}

func TestCardAligned(t *testing.T) {
	for _, profile := range []termenv.Profile{termenv.Ascii, termenv.ANSI, termenv.ANSI256, termenv.TrueColor} {
		lipgloss.SetColorProfile(profile)
		var p ipPureResp
		_ = json.Unmarshal([]byte(ipPureSample), &p)
		r := &Result{Proxy: "socks5://127.0.0.1:1080"}
		_ = p.apply(r)
		ms := 85
		r.LatencyMs = &ms
		assertAligned(t, renderCard(r, nil))

		var a ipAPIResp
		_ = json.Unmarshal([]byte(ipAPISample), &a)
		r2 := &Result{Errors: []string{"IPPure: 超时"}}
		_ = a.apply(r2)
		assertAligned(t, renderCard(r2, errors.New("超时")))

		r3 := &Result{Errors: []string{"IPPure: connection refused", "ip-api: 超时"}}
		assertAligned(t, renderCard(r3, errors.New("connection refused")))
	}
}

func TestRiskBar(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	for _, s := range []int{0, 7, 50, 100} {
		if w := lipgloss.Width(riskBar(s)); w != barCells {
			t.Errorf("riskBar(%d) 宽度 %d", s, w)
		}
	}
	if got := strings.Count(riskBar(100), "█"); got != barCells {
		t.Errorf("100 分应填满，得到 %d", got)
	}
	if got := strings.Count(riskBar(1), "█"); got != 1 {
		t.Errorf("1 分至少填一格，得到 %d", got)
	}
}

// IPPure 出错时应回退到 ip-api，并记下 IPPure 的错误
func TestFallbackToIPAPI(t *testing.T) {
	pure := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer pure.Close()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(ipAPISample))
	}))
	defer api.Close()
	oldPure, oldAPI := ipPureURL, ipAPIURL
	ipPureURL, ipAPIURL = pure.URL, api.URL
	defer func() { ipPureURL, ipAPIURL = oldPure, oldAPI }()

	c, _, err := newClient("")
	if err != nil {
		t.Fatal(err)
	}
	var r Result
	queryInfo(context.Background(), c, 3*time.Second, &r)
	if r.Source != "ip-api" || r.IP != "13.112.0.1" {
		t.Fatalf("没有回退到 ip-api：%+v", r)
	}
	if len(r.Errors) != 1 || r.Errors[0] != "IPPure: HTTP 500" {
		t.Fatalf("应记下 IPPure 的错误：%v", r.Errors)
	}
	lipgloss.SetColorProfile(termenv.Ascii)
	card := renderCard(&r, nil)
	assertAligned(t, card)
	if !strings.Contains(card, "ip-api（IPPure 不可用）") || !strings.Contains(card, "备用接口无此数据") {
		t.Fatalf("回退卡片缺少说明：\n%s", card)
	}
	t.Log("\n" + card)
}

func sampleResult(t *testing.T) *Result {
	t.Helper()
	var p ipPureResp
	if err := json.Unmarshal([]byte(ipPureSample), &p); err != nil {
		t.Fatal(err)
	}
	r := &Result{}
	_ = p.apply(r)
	ms := 85
	r.LatencyMs = &ms
	return r
}

// 样式 1：两行各自居中，国旗占位在第一行开头
func TestCompactLayout(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	r := sampleResult(t)

	blk := renderCompact(r, nil, flagCode)
	if len(blk.lines) != 2 || blk.flagCol != -1 {
		t.Fatalf("flagCode 排版不对：%#v", blk)
	}
	if !strings.Contains(blk.lines[0], "[US]  203.0.113.7  [85ms]") ||
		!strings.Contains(blk.lines[1], "[住宅IP]  [原生]  [纯净7]") {
		t.Fatalf("内容不对：\n%s", strings.Join(blk.lines, "\n"))
	}

	blk = renderCompact(r, nil, flagImage)
	w0 := lipgloss.Width(blk.lines[0])
	if blk.flagCol < 0 || !strings.HasPrefix(blk.lines[0][blk.flagCol:], "    203.0.113.7") {
		t.Fatalf("国旗占位不对：flagCol=%d %q", blk.flagCol, blk.lines[0])
	}
	// 两行居中：左边距之差不超过 1
	lead := func(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }
	w1 := lipgloss.Width(blk.lines[1])
	l0, l1 := blk.flagCol, lead(blk.lines[1])      // 第一行开头是国旗占位（空格），内容从 flagCol 算起
	center0, center1 := 2*l0+(w0-l0), 2*l1+(w1-l1) // 中心位置的 2 倍
	if d := center0 - center1; d < -2 || d > 2 {
		t.Fatalf("两行没有居中：\n%s", strings.Join(blk.lines, "\n"))
	}

	// 回退到 ip-api：没有原生和风险分；机房为黄色标签
	res := false
	r.Residential, r.Broadcast, r.FraudScore = &res, nil, nil
	blk = renderCompact(r, nil, flagNone)
	if !strings.Contains(blk.lines[1], "[机房IP]") || strings.Contains(blk.lines[1], "原生") {
		t.Fatalf("机房排版不对：%q", blk.lines[1])
	}

	// 失败：一行红色说明
	blk = renderCompact(&Result{Errors: []string{"IPPure: 超时", "ip-api: 超时"}}, nil, flagImage)
	if len(blk.lines) != 1 || blk.flagCol != -1 || !strings.Contains(blk.lines[0], "IPPure: 超时；ip-api: 超时") {
		t.Fatalf("失败排版不对：%#v", blk)
	}
}

func TestCompactColored(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(termenv.Ascii)
	blk := renderCompact(sampleResult(t), nil, flagImage)
	// 真彩色下标签有淡色底（48;2;...），且两侧各留一格
	if !strings.Contains(blk.lines[1], "48;2;") || !strings.Contains(blk.lines[1], "住宅IP") {
		t.Fatalf("标签应有底色：%q", blk.lines[1])
	}
	if w := lipgloss.Width(chip("住宅IP", gOk, 0.11, true)); w != lipgloss.Width("住宅IP")+2 {
		t.Fatalf("标签两侧应各留一格，宽度 %d", w)
	}
}

func TestBlend(t *testing.T) {
	if got := blend(gOk, 0); got != gSurface {
		t.Errorf("alpha=0 应为背景色，得到 %s", got)
	}
	if got := blend(gOk, 1); got != gOk {
		t.Errorf("alpha=1 应为原色，得到 %s", got)
	}
}
