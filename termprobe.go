package main

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"
)

// termInfo 是向终端查询到的能力
type termInfo struct {
	sixel        bool
	cellW, cellH int // 单个字符格的像素大小；查不到时为 0
	answered     bool
	raw          string // 终端的原始回应（排查用）
}

var (
	reDA1  = regexp.MustCompile(`\x1b\[\?([0-9;]*)c`)
	reCell = regexp.MustCompile(`\x1b\[6;(\d+);(\d+)t`)
)

// probeTerminal 向终端发查询：CSI 16 t（字符格像素大小）和 DA1（设备属性，含 4 表示支持 Sixel）。
// DA1 几乎所有终端都会回应，放在最后当作结束标记。stdin、stdout 都必须是终端。
func probeTerminal(timeout time.Duration) termInfo {
	var info termInfo
	in, out := int(os.Stdin.Fd()), int(os.Stdout.Fd())
	if !term.IsTerminal(in) || !term.IsTerminal(out) {
		return info
	}
	old, err := term.MakeRaw(in)
	if err != nil {
		return info
	}
	defer term.Restore(in, old)

	if _, err := os.Stdout.WriteString("\x1b[16t\x1b[c"); err != nil {
		return info
	}

	got := make(chan string, 1)
	go func() {
		var buf strings.Builder
		b := make([]byte, 256)
		for {
			n, err := os.Stdin.Read(b)
			if n > 0 {
				buf.Write(b[:n])
				if reDA1.MatchString(buf.String()) {
					got <- buf.String()
					return
				}
			}
			if err != nil {
				got <- buf.String()
				return
			}
		}
	}()

	var resp string
	select {
	case resp = <-got:
	case <-time.After(timeout):
		return info // 终端不回应：当作不支持
	}
	info.raw = strings.ReplaceAll(resp, "\x1b", "ESC")
	if m := reDA1.FindStringSubmatch(resp); m != nil {
		info.answered = true
		for _, p := range strings.Split(m[1], ";") {
			if p == "4" {
				info.sixel = true
			}
		}
	}
	if m := reCell.FindStringSubmatch(resp); m != nil {
		info.cellH, _ = strconv.Atoi(m[1])
		info.cellW, _ = strconv.Atoi(m[2])
	}
	return info
}
