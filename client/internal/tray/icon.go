package tray

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"sync"
)

var (
	iconOnlineOnce  sync.Once
	iconOnlineBytes []byte
	iconOfflineOnce sync.Once
	iconOfflineData []byte
)

// DefaultIconPNG 生成紧凑、清晰的纯几何 32x32 PNG 托盘图标（零 Emoji、无外部文件依赖）。
func DefaultIconPNG(online bool) []byte {
	if online {
		iconOnlineOnce.Do(func() { iconOnlineBytes = renderGeometricIcon(true) })
		return iconOnlineBytes
	}
	iconOfflineOnce.Do(func() { iconOfflineData = renderGeometricIcon(false) })
	return iconOfflineData
}

func renderGeometricIcon(online bool) []byte {
	const size = 32
	img := image.NewRGBA(image.Rect(0, 0, size, size))

	bg := color.RGBA{R: 24, G: 24, B: 29, A: 255}
	border := color.RGBA{R: 59, G: 130, B: 246, A: 255}
	glyph := color.RGBA{R: 244, G: 244, B: 245, A: 255}
	dot := color.RGBA{R: 148, G: 163, B: 184, A: 255}
	if online {
		dot = color.RGBA{R: 52, G: 211, B: 153, A: 255}
	}

	// 圆角方形底板
	for y := 2; y < size-2; y++ {
		for x := 2; x < size-2; x++ {
			if (x < 5 || x >= size-5) && (y < 5 || y >= size-5) {
				dx := minInt(x-2, size-3-x)
				dy := minInt(y-2, size-3-y)
				if dx+dy < 2 {
					continue
				}
			}
			c := bg
			if x == 2 || x == size-3 || y == 2 || y == size-3 {
				c = border
			}
			img.SetRGBA(x, y, c)
		}
	}

	// 几何显示器外框 (8..23, 8..19)
	for x := 8; x <= 23; x++ {
		img.SetRGBA(x, 8, glyph)
		img.SetRGBA(x, 9, glyph)
		img.SetRGBA(x, 18, glyph)
		img.SetRGBA(x, 19, glyph)
	}
	for y := 8; y <= 19; y++ {
		img.SetRGBA(8, y, glyph)
		img.SetRGBA(9, y, glyph)
		img.SetRGBA(22, y, glyph)
		img.SetRGBA(23, y, glyph)
	}
	// 显示器底座立柱与横杠
	for y := 20; y <= 22; y++ {
		img.SetRGBA(15, y, glyph)
		img.SetRGBA(16, y, glyph)
	}
	for x := 12; x <= 19; x++ {
		img.SetRGBA(x, 23, glyph)
		img.SetRGBA(x, 24, glyph)
	}

	// 右下角状态圆点
	for y := 21; y <= 26; y++ {
		for x := 21; x <= 26; x++ {
			dx := x - 23
			dy := y - 23
			if dx*dx+dy*dy <= 7 {
				img.SetRGBA(x, y, dot)
			}
		}
	}

	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
