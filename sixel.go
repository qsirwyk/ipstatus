package main

import (
	"fmt"
	"image"
	"sort"
	"strings"
)

// encodeSixel 把图片编码成 Sixel（DEC 终端图片协议，Windows Terminal 1.22+、xterm、WezTerm、foot、iTerm2 等支持）。
// 透明像素（alpha < 128）不画，保留终端原有背景。
// 颜色尽量用原色：不同颜色超过 256 种（调色板上限）时，逐级降低每通道精度直到放得下。
func encodeSixel(img *image.RGBA) string {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()

	// 先还原预乘 alpha，得到每个像素的实际颜色（-1 表示透明）
	px := make([]int, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := img.RGBAAt(b.Min.X+x, b.Min.Y+y)
			if c.A < 128 {
				px[y*w+x] = -1
				continue
			}
			r, g, bl := int(c.R), int(c.G), int(c.B)
			if c.A < 255 {
				r, g, bl = min(255, r*255/int(c.A)), min(255, g*255/int(c.A)), min(255, bl*255/int(c.A))
			}
			px[y*w+x] = r<<16 | g<<8 | bl
		}
	}
	var idx []int     // 每个像素的调色板序号
	var palette []int // 序号 -> 0xRRGGBB
	for bits := 8; bits >= 3; bits-- {
		mask := (0xff << (8 - bits)) & 0xff
		m := mask<<16 | mask<<8 | mask
		seen := map[int]int{}
		palette = palette[:0]
		idx = make([]int, len(px))
		for i, c := range px {
			if c < 0 {
				idx[i] = -1
				continue
			}
			q := c & m
			n, ok := seen[q]
			if !ok {
				n = len(palette)
				seen[q] = n
				palette = append(palette, q)
			}
			idx[i] = n
		}
		if len(palette) <= 256 {
			break
		}
	}
	colors := make([]int, len(palette))
	for i := range colors {
		colors[i] = i
	}
	sort.Ints(colors)

	var s strings.Builder
	// P2=1：值为 0 的像素保持透明；"1;1;w;h：像素宽高比 1:1，并声明尺寸
	fmt.Fprintf(&s, "\x1bP0;1;0q\"1;1;%d;%d", w, h)
	for _, i := range colors {
		c := palette[i]
		pct := func(v int) int { return (v*100 + 127) / 255 }
		fmt.Fprintf(&s, "#%d;2;%d;%d;%d", i, pct(c>>16&0xff), pct(c>>8&0xff), pct(c&0xff))
	}
	for band := 0; band < h; band += 6 {
		first := true
		for _, ci := range colors {
			// 这一条带里这个颜色每一列的 6 位图案
			row := make([]byte, w)
			any := false
			for x := 0; x < w; x++ {
				var bits byte
				for dy := 0; dy < 6 && band+dy < h; dy++ {
					if idx[(band+dy)*w+x] == ci {
						bits |= 1 << dy
					}
				}
				row[x] = bits
				any = any || bits != 0
			}
			if !any {
				continue
			}
			if !first {
				s.WriteByte('$') // 回到本条带开头，叠加画下一个颜色
			}
			first = false
			fmt.Fprintf(&s, "#%d", ci)
			writeSixelRLE(&s, row)
		}
		if band+6 < h {
			s.WriteByte('-') // 下一条带
		}
	}
	s.WriteString("\x1b\\")
	return s.String()
}

func writeSixelRLE(s *strings.Builder, row []byte) {
	// 去掉行尾空白列
	end := len(row)
	for end > 0 && row[end-1] == 0 {
		end--
	}
	for i := 0; i < end; {
		j := i
		for j < end && row[j] == row[i] {
			j++
		}
		ch := byte(63 + row[i])
		if n := j - i; n > 3 {
			fmt.Fprintf(s, "!%d%c", n, ch)
		} else {
			for k := 0; k < n; k++ {
				s.WriteByte(ch)
			}
		}
		i = j
	}
}
