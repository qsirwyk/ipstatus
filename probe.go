package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 用变量而不是常量，方便测试时换成本地假服务器
var (
	ipPureURL = "https://my.ippure.com/v1/info"
	ipAPIURL  = "http://ip-api.com/json/?fields=status,message,country,countryCode,regionName,city,isp,as,hosting,query"
)

var latencyURLs = []string{
	"http://cp.cloudflare.com/generate_204",
	"http://www.gstatic.com/generate_204",
}

// Result 是合并后的查询结果，也是 --json 的输出格式。
// 指针字段为 nil 表示数据源没有提供这一项。
type Result struct {
	IP          string   `json:"ip,omitempty"`
	Country     string   `json:"country,omitempty"`
	CountryCode string   `json:"countryCode,omitempty"`
	Region      string   `json:"region,omitempty"`
	City        string   `json:"city,omitempty"`
	ASN         int      `json:"asn,omitempty"`
	Org         string   `json:"org,omitempty"`
	Residential *bool    `json:"residential"`
	Broadcast   *bool    `json:"broadcast"`
	FraudScore  *int     `json:"fraudScore"`
	LatencyMs   *int     `json:"latencyMs"`
	Source      string   `json:"source,omitempty"` // "ippure" / "ip-api"
	Proxy       string   `json:"proxy,omitempty"`  // 用到的代理（已隐去密码）
	Errors      []string `json:"errors,omitempty"`
}

// OK 表示拿到了出口 IP
func (r *Result) OK() bool { return r.IP != "" }

// newClient 返回走指定代理的 HTTP 客户端。proxyArg 为空时遵循 HTTPS_PROXY / HTTP_PROXY / ALL_PROXY。
// 每次请求都新建连接，延迟测的是完整的「建连 + 请求」时间。
func newClient(proxyArg string) (*http.Client, string, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DisableKeepAlives = true
	shown := ""
	switch {
	case proxyArg != "":
		u, err := parseProxy(proxyArg)
		if err != nil {
			return nil, "", err
		}
		tr.Proxy = http.ProxyURL(u)
		shown = redact(u)
	default:
		envProxy := http.ProxyFromEnvironment
		all := firstEnv("ALL_PROXY", "all_proxy")
		var allURL *url.URL
		if all != "" {
			if u, err := parseProxy(all); err == nil {
				allURL = u
			}
		}
		tr.Proxy = func(req *http.Request) (*url.URL, error) {
			u, err := envProxy(req)
			if u == nil && err == nil && allURL != nil {
				return allURL, nil
			}
			return u, err
		}
		// 只用于显示：按 https 请求取一次环境代理
		if req, err := http.NewRequest("GET", ipPureURL, nil); err == nil {
			if u, _ := tr.Proxy(req); u != nil {
				shown = redact(u)
			}
		}
	}
	return &http.Client{Transport: tr}, shown, nil
}

func parseProxy(s string) (*url.URL, error) {
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("代理地址无效：%s", s)
	}
	switch u.Scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, fmt.Errorf("不支持的代理协议 %q（可用 http、https、socks5、socks5h）", u.Scheme)
	}
	return u, nil
}

func redact(u *url.URL) string {
	c := *u
	if c.User != nil {
		c.User = url.User(c.User.Username())
	}
	return c.String()
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}

func getJSON(ctx context.Context, c *http.Client, rawURL string, v any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ipstatus/"+version)
	resp, err := c.Do(req)
	if err != nil {
		return shortErr(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return shortErr(err)
	}
	if err := json.Unmarshal(body, v); err != nil {
		return errors.New("返回的不是有效 JSON")
	}
	return nil
}

// shortErr 把 net/http 冗长的错误压成一句话
func shortErr(err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("超时")
	case errors.Is(err, context.Canceled):
		return errors.New("已取消")
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	for _, m := range []struct{ key, zh string }{
		{"connection refused", "连接被拒绝"},
		{"actively refused", "连接被拒绝"}, // Windows 的说法
		{"no such host", "域名解析失败"},
		{"i/o timeout", "超时"},
		{"timeout awaiting", "超时"},
		{"connection reset", "连接被重置"},
		{"forcibly closed", "连接被重置"}, // Windows 的说法
		{"network is unreachable", "网络不可达"},
		{"proxy authentication required", "代理认证失败"},
		{"eof", "连接被提前关闭"},
	} {
		if strings.Contains(lower, m.key) {
			return errors.New(m.zh)
		}
	}
	if i := strings.LastIndex(msg, ": "); i >= 0 && len(msg)-i < 80 {
		return errors.New(msg[i+2:])
	}
	return err
}

type ipPureResp struct {
	IP            string   `json:"ip"`
	ASN           int      `json:"asn"`
	ASOrg         string   `json:"asOrganization"`
	Country       string   `json:"country"`
	CountryCode   string   `json:"countryCode"`
	Region        string   `json:"region"`
	City          string   `json:"city"`
	FraudScore    *float64 `json:"fraudScore"`
	IsResidential *bool    `json:"isResidential"`
	IsBroadcast   *bool    `json:"isBroadcast"`
}

func (p *ipPureResp) apply(r *Result) error {
	if p.IP == "" {
		return errors.New("未返回 IP")
	}
	r.IP, r.ASN, r.Org = p.IP, p.ASN, p.ASOrg
	r.Country, r.CountryCode, r.Region, r.City = p.Country, p.CountryCode, p.Region, p.City
	r.Residential, r.Broadcast = p.IsResidential, p.IsBroadcast
	if p.FraudScore != nil && *p.FraudScore >= 0 && *p.FraudScore <= 100 {
		s := int(math.Round(*p.FraudScore))
		r.FraudScore = &s
	}
	r.Source = "ippure"
	return nil
}

type ipAPIResp struct {
	Status      string `json:"status"`
	Message     string `json:"message"`
	Query       string `json:"query"`
	Country     string `json:"country"`
	CountryCode string `json:"countryCode"`
	RegionName  string `json:"regionName"`
	City        string `json:"city"`
	ISP         string `json:"isp"`
	AS          string `json:"as"` // 形如 "AS64500 Example Networks"
	Hosting     *bool  `json:"hosting"`
}

func (p *ipAPIResp) apply(r *Result) error {
	if p.Status != "" && p.Status != "success" {
		if p.Message != "" {
			return errors.New(p.Message)
		}
		return errors.New(p.Status)
	}
	if p.Query == "" {
		return errors.New("未返回 IP")
	}
	r.IP, r.Org = p.Query, p.ISP
	r.Country, r.CountryCode, r.Region, r.City = p.Country, p.CountryCode, p.RegionName, p.City
	if f := strings.Fields(p.AS); len(f) > 0 && len(f[0]) > 2 && strings.EqualFold(f[0][:2], "AS") {
		r.ASN, _ = strconv.Atoi(f[0][2:])
	}
	if p.Hosting != nil {
		res := !*p.Hosting // hosting=true 视为机房
		r.Residential = &res
	}
	r.Source = "ip-api"
	return nil
}

// queryInfo 先问 IPPure，失败再问 ip-api
func queryInfo(ctx context.Context, c *http.Client, timeout time.Duration, r *Result) {
	pureCtx, cancel := context.WithTimeout(ctx, min(timeout, 6*time.Second))
	var pure ipPureResp
	err := getJSON(pureCtx, c, ipPureURL, &pure)
	cancel()
	if err == nil {
		if err = pure.apply(r); err == nil {
			return
		}
	}
	r.Errors = append(r.Errors, "IPPure: "+err.Error())

	apiCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var api ipAPIResp
	err = getJSON(apiCtx, c, ipAPIURL, &api)
	if err == nil {
		err = api.apply(r)
	}
	if err != nil {
		r.Errors = append(r.Errors, "ip-api: "+err.Error())
	}
}

// measureLatency 经代理请求 generate_204 三次（每次新连接），取中位数（毫秒）。
// 计时从发起请求到收到响应首字节，包含经代理建连的时间，即「真连接延迟」。
func measureLatency(ctx context.Context, c *http.Client, timeout time.Duration) (int, error) {
	var lastErr error
	for _, u := range latencyURLs {
		var samples []time.Duration
		for i := 0; i < 3; i++ {
			d, err := oneLatency(ctx, c, u, timeout)
			if err != nil {
				lastErr = err
				break
			}
			samples = append(samples, d)
		}
		if len(samples) > 0 {
			sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
			ms := int(samples[len(samples)/2].Milliseconds())
			return max(ms, 1), nil
		}
	}
	return 0, lastErr
}

func oneLatency(ctx context.Context, c *http.Client, rawURL string, timeout time.Duration) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var start time.Time
	var first time.Duration
	trace := &httptrace.ClientTrace{
		GotFirstResponseByte: func() { first = time.Since(start) },
	}
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), "GET", rawURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "ipstatus/"+version)
	start = time.Now()
	resp, err := c.Do(req)
	if err != nil {
		return 0, shortErr(err)
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if first == 0 {
		first = time.Since(start)
	}
	return first, nil
}
