//go:build windows

package main

import (
	"os"

	"github.com/muesli/termenv"
	"golang.org/x/sys/windows"
)

// setupConsole 让老式 Windows 控制台按 UTF-8 输出，并打开 ANSI 颜色支持
func setupConsole() {
	_ = windows.SetConsoleOutputCP(65001)
	for _, f := range []*os.File{os.Stdout, os.Stderr} {
		h := windows.Handle(f.Fd())
		var mode uint32
		if windows.GetConsoleMode(h, &mode) == nil {
			_ = windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
		}
	}
}

// detectProfile：termenv 在 Windows 控制台上会判成不支持颜色。
// setupConsole 已打开 VT 处理，Windows 10 1607 起的控制台和 Windows Terminal 都支持真彩色。
func detectProfile() termenv.Profile { return termenv.TrueColor }
