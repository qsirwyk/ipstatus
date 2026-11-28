//go:build !windows

package main

import "github.com/muesli/termenv"

func setupConsole() {}

// detectProfile 按 TERM / COLORTERM 判断终端支持的颜色数
func detectProfile() termenv.Profile { return termenv.EnvColorProfile() }
