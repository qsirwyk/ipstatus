package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// decodeSixel 是只支持本程序输出格式的最小解码器，用来验证编码结果
func decodeSixel(t *testing.T, s string) *image.RGBA {
	t.Helper()
	if !strings.HasPrefix(s, "\x1bP0;1;0q") || !strings.HasSuffix(s, "\x1b\\") {
		t.Fatalf("Sixel 头尾不对：%q", s[:min(20, len(s))])
	}
	body := strings.TrimSuffix(strings.TrimPrefix(s, "\x1bP0;1;0q"), "\x1b\\")
	m := regexp.MustCompile(`^"1;1;(\d+);(\d+)`).FindStringSubmatch(body)
	if m == nil {
		t.Fatal("缺少尺寸声明")
	}
	w, _ := strconv.Atoi(m[1])
	h, _ := strconv.Atoi(m[2])
	body = body[len(m[0]):]
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	pal := map[int]color.RGBA{}
	cur, x, band := 0, 0, 0
	for i := 0; i < len(body); {
		c := body[i]
		switch {
		case c == '#':
			j := i + 1
			for j < len(body) && (body[j] >= '0' && body[j] <= '9' || body[j] == ';') {
				j++
			}
			parts := strings.Split(body[i+1:j], ";")
			n, _ := strconv.Atoi(parts[0])
			if len(parts) == 5 {
				r, _ := strconv.Atoi(parts[2])
				g, _ := strconv.Atoi(parts[3])
				b, _ := strconv.Atoi(parts[4])
				pal[n] = color.RGBA{uint8(r * 255 / 100), uint8(g * 255 / 100), uint8(b * 255 / 100), 255}
			}
			cur = n
			i = j
		case c == '$':
			x = 0
			i++
		case c == '-':
			x = 0
			band += 6
			i++
		case c == '!':
			j := i + 1
			for body[j] >= '0' && body[j] <= '9' {
				j++
			}
			n, _ := strconv.Atoi(body[i+1 : j])
			for k := 0; k < n; k++ {
				paint(img, pal[cur], x, band, body[j]-63)
				x++
			}
			i = j + 1
		case c >= 63 && c <= 126:
			paint(img, pal[cur], x, band, c-63)
			x++
			i++
		default:
			t.Fatalf("意外字符 %q", c)
		}
	}
	return img
}

func paint(img *image.RGBA, c color.RGBA, x, band int, bits byte) {
	for dy := 0; dy < 6; dy++ {
		if bits&(1<<dy) != 0 {
			img.SetRGBA(x, band+dy, c)
		}
	}
}

func TestFlagSixelRoundTrip(t *testing.T) {
	for _, cc := range []string{"US", "CN", "JP", "HK", "GB", "DE"} {
		s := flagSixel(cc, 10, 20)
		if s == "" {
			t.Fatalf("%s 没有国旗", cc)
		}
		img := decodeSixel(t, s)
		// 2 格宽 20px；国旗 4:3 居中，上方有透明行
		if img.Bounds().Dx() != 20 || img.Bounds().Dy() > 20 {
			t.Fatalf("%s 尺寸 %v", cc, img.Bounds())
		}
		if img.RGBAAt(0, 0).A != 0 {
			t.Errorf("%s 左上角应透明", cc)
		}
		if img.RGBAAt(10, img.Bounds().Dy()-3).A == 0 {
			t.Errorf("%s 国旗区域不应透明", cc)
		}
		if os.Getenv("SIXEL_PREVIEW") != "" {
			big := scaleUp(img, 8)
			f, _ := os.Create(os.Getenv("SIXEL_PREVIEW") + "/" + cc + ".png")
			_ = png.Encode(f, big)
			f.Close()
		}
	}
	if flagSixel("ZZ", 10, 20) != "" {
		t.Error("不存在的国家代码应返回空")
	}
}

func scaleUp(src *image.RGBA, k int) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx()*k, b.Dy()*k))
	for y := 0; y < b.Dy()*k; y++ {
		for x := 0; x < b.Dx()*k; x++ {
			c := src.RGBAAt(x/k, y/k)
			if c.A == 0 {
				c = color.RGBA{30, 33, 40, 255} // 透明处画成 surfaceBg，方便看
			}
			dst.SetRGBA(x, y, c)
		}
	}
	return dst
}
