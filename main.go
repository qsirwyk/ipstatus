// ipstatus：查看当前出口 IP、归属地、住宅/机房、原生/广播、欺诈风险分和延迟。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"golang.org/x/term"
)

var version = "dev" // 发布时由 -ldflags "-X main.version=..." 写入

const usage = `ipstatus：查看当前出口 IP、归属地、住宅/机房、原生/广播、欺诈风险分和延迟

用法：
  ipstatus [选项]

选项：
  -1                 样式 1（默认）：两行紧凑布局，和 singbox-multiport-gui 的出口单元格一样
  -2                 样式 2：带边框的详细卡片
      --style N      同 -1 / -2
      --flag MODE    样式 1 的国旗：auto（默认，终端支持 Sixel 图片就画国旗，否则显示国家代码）、
                     image（强制画图）、emoji、code、none
  -s, --short        单行输出
      --json         输出 JSON（给脚本用）
  -x, --proxy URL    经指定代理查询，如 socks5://127.0.0.1:1080、http://user:pass@host:8080
                     不指定时遵循 HTTPS_PROXY / HTTP_PROXY / ALL_PROXY 环境变量
  -t, --timeout DUR  每个请求的超时，默认 8s
      --no-color     不上色（设置了 NO_COLOR 或输出不是终端时也不上色）
  -v, --version      显示版本
  -h, --help         显示帮助

数据来源：IPPure（my.ippure.com），不可用时回退 ip-api.com（没有原生/广播和风险分）。
延迟：经代理请求 generate_204 三次（每次新建连接），取中位数。
`

func main() {
	var (
		short, asJSON, noColor, showVer bool
		style1, style2                  bool
		style                           int
		proxyArg, flagArg               string
		timeout                         time.Duration
	)
	fs := flag.NewFlagSet("ipstatus", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	fs.BoolVar(&style1, "1", false, "")
	fs.BoolVar(&style2, "2", false, "")
	fs.IntVar(&style, "style", 1, "")
	fs.StringVar(&flagArg, "flag", "auto", "")
	fs.BoolVar(&short, "s", false, "")
	fs.BoolVar(&short, "short", false, "")
	fs.BoolVar(&asJSON, "json", false, "")
	fs.BoolVar(&noColor, "no-color", false, "")
	fs.BoolVar(&showVer, "v", false, "")
	fs.BoolVar(&showVer, "version", false, "")
	fs.StringVar(&proxyArg, "x", "", "")
	fs.StringVar(&proxyArg, "proxy", "", "")
	fs.DurationVar(&timeout, "t", 8*time.Second, "")
	fs.DurationVar(&timeout, "timeout", 8*time.Second, "")
	if err := fs.Parse(os.Args[1:]); err != nil {
		if err == flag.ErrHelp {
			os.Exit(0)
		}
		os.Exit(2)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "ipstatus：多余的参数 %q（用法见 ipstatus -h）\n", fs.Arg(0))
		os.Exit(2)
	}
	if showVer {
		fmt.Println("ipstatus " + strings.TrimPrefix(version, "v"))
		return
	}
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	if style1 {
		style = 1
	}
	if style2 {
		style = 2
	}
	if style != 1 && style != 2 {
		fmt.Fprintln(os.Stderr, "ipstatus：--style 只能是 1 或 2")
		os.Exit(2)
	}
	modes := map[string]flagMode{"auto": -1, "image": flagImage, "emoji": flagEmoji, "code": flagCode, "none": flagNone}
	fmode, ok := modes[flagArg]
	if !ok {
		fmt.Fprintln(os.Stderr, "ipstatus：--flag 只能是 auto、image、emoji、code、none")
		os.Exit(2)
	}

	setupConsole()
	stdoutTTY := term.IsTerminal(int(os.Stdout.Fd()))
	if noColor || asJSON || !stdoutTTY || os.Getenv("NO_COLOR") != "" {
		lipgloss.SetColorProfile(termenv.Ascii)
	} else {
		lipgloss.SetColorProfile(detectProfile())
	}

	client, shownProxy, err := newClient(proxyArg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ipstatus："+err.Error())
		os.Exit(2)
	}

	// 样式 1 要画国旗图片时，和网络查询同时向终端询问是否支持 Sixel、字符格多大
	compact := style == 1 && !short && !asJSON
	colored := lipgloss.ColorProfile() != termenv.Ascii
	if compact && !colored && fmode != flagNone {
		fmode = flagCode // 不上色（重定向、NO_COLOR）时不输出图片
	}
	var tinfo termInfo
	probeDone := make(chan struct{})
	if compact && (fmode == -1 || fmode == flagImage) {
		go func() {
			defer close(probeDone)
			tinfo = probeTerminal(time.Second)
			// 排查用：IPSTATUS_DEBUG=文件路径 时记下终端的回应
			if p := os.Getenv("IPSTATUS_DEBUG"); p != "" {
				_ = os.WriteFile(p, []byte(fmt.Sprintf("%+v\n", tinfo)), 0o644)
			}
		}()
	} else {
		close(probeDone)
	}

	stop := startSpinner(!asJSON && term.IsTerminal(int(os.Stderr.Fd())))
	res := &Result{Proxy: shownProxy}
	var latErr error
	ctx := context.Background()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); queryInfo(ctx, client, timeout, res) }()
	var latMs int
	go func() { defer wg.Done(); latMs, latErr = measureLatency(ctx, client, timeout) }()
	wg.Wait()
	<-probeDone
	stop()
	if latErr == nil {
		res.LatencyMs = &latMs
	}

	switch {
	case asJSON:
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		_ = enc.Encode(res)
	case short:
		fmt.Println(renderLine(res, latErr))
	case compact:
		if fmode == -1 {
			fmode = flagCode
			if tinfo.sixel {
				fmode = flagImage
			}
		}
		sixel := ""
		if fmode == flagImage {
			sixel = flagSixel(res.CountryCode, tinfo.cellW, tinfo.cellH)
			if sixel == "" {
				fmode = flagCode // 图集里没有这个国家
			}
		}
		printCompact(renderCompact(res, latErr, fmode), sixel)
	default:
		fmt.Println(renderCard(res, latErr))
	}
	if !res.OK() {
		os.Exit(1)
	}
}

// startSpinner 在 stderr 上转圈，返回停止并擦除的函数
func startSpinner(enabled bool) func() {
	if !enabled {
		return func() {}
	}
	frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		t := time.NewTicker(80 * time.Millisecond)
		defer t.Stop()
		for i := 0; ; i++ {
			fmt.Fprintf(os.Stderr, "\r%s 正在查询出口 IP…", frames[i%len(frames)])
			select {
			case <-done:
				fmt.Fprint(os.Stderr, "\r\033[K")
				return
			case <-t.C:
			}
		}
	}()
	return func() { close(done); <-finished }
}
