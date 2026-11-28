package main

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/png"
	"strings"
	"sync"
)

// 国旗图集与 singbox-multiport-gui 相同：Flagpedia 40x30 图标，按国家代码字母序排成 16 列，
// 每格四周各留 1 像素（格子 42x32）。
var (
	//go:embed flags/flags.png
	flagAtlasPNG []byte
	//go:embed flags/codes.txt
	flagCodes string
)

const (
	flagCols  = 16
	flagW     = 40
	flagH     = 30
	flagTileW = flagW + 2
	flagTileH = flagH + 2
)

var (
	atlasOnce sync.Once
	atlas     image.Image
)

// lookupFlag 返回国家代码对应的 40x30 国旗，没有时返回 nil
func lookupFlag(code string) image.Image {
	code = strings.ToLower(code)
	if len(code) != 2 {
		return nil
	}
	idx := -1
	for i := 0; i+1 < len(flagCodes); i += 2 {
		if flagCodes[i:i+2] == code {
			idx = i / 2
			break
		}
	}
	if idx < 0 {
		return nil
	}
	atlasOnce.Do(func() { atlas, _ = png.Decode(bytes.NewReader(flagAtlasPNG)) })
	if atlas == nil {
		return nil
	}
	x := idx%flagCols*flagTileW + 1
	y := idx/flagCols*flagTileH + 1
	return subImage(atlas, image.Rect(x, y, x+flagW, y+flagH))
}

func subImage(img image.Image, r image.Rectangle) image.Image {
	if s, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	}); ok {
		return s.SubImage(r)
	}
	return nil
}

// scaleImage 用 4x4 超采样把图缩放到 w x h（国旗只缩小，效果足够平滑）
func scaleImage(src image.Image, w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	b := src.Bounds()
	const ss = 4
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var r, g, bl, a uint32
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					fx := (float64(x) + (float64(sx)+0.5)/ss) * float64(b.Dx()) / float64(w)
					fy := (float64(y) + (float64(sy)+0.5)/ss) * float64(b.Dy()) / float64(h)
					c := color.RGBAModel.Convert(src.At(b.Min.X+int(fx), b.Min.Y+int(fy))).(color.RGBA)
					r += uint32(c.R)
					g += uint32(c.G)
					bl += uint32(c.B)
					a += uint32(c.A)
				}
			}
			n := uint32(ss * ss)
			dst.SetRGBA(x, y, color.RGBA{uint8(r / n), uint8(g / n), uint8(bl / n), uint8(a / n)})
		}
	}
	return dst
}

// emojiFlag 把国家代码转成国旗 emoji（区域指示符号对）
func emojiFlag(code string) string {
	code = strings.ToUpper(code)
	if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
		return ""
	}
	return string([]rune{rune(code[0]-'A') + 0x1F1E6, rune(code[1]-'A') + 0x1F1E6})
}

func newTransparent(w, h int) *image.RGBA { return image.NewRGBA(image.Rect(0, 0, w, h)) }
