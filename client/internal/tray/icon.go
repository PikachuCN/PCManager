package tray

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"sync"

	"github.com/pcmanager/pcmanager-agent/assets"
)

var (
	iconOnlineOnce   sync.Once
	iconOnlineBytes  []byte
	iconOfflineOnce  sync.Once
	iconOfflineBytes []byte
)

// DefaultIconPNG 复用与 Windows .exe .rsrc 统一的高清 64x64 品牌图标，
// 在离线态下将右下角守护指示圆点平滑着墨为柔和灰/琥珀色以区分在线态（零 Emoji）。
func DefaultIconPNG(online bool) []byte {
	if online {
		iconOnlineOnce.Do(func() {
			if len(assets.AppIconPNG) > 0 {
				iconOnlineBytes = assets.AppIconPNG
			}
		})
		return iconOnlineBytes
	}
	iconOfflineOnce.Do(func() {
		iconOfflineBytes = tintOfflineBadge(assets.AppIconPNG)
	})
	return iconOfflineBytes
}

func tintOfflineBadge(srcPNG []byte) []byte {
	img, err := png.Decode(bytes.NewReader(srcPNG))
	if err != nil {
		return srcPNG
	}
	b := img.Bounds()
	dst := image.NewNRGBA(b)
	draw.Draw(dst, b, img, b.Min, draw.Src)

	cx := int(float64(b.Dx()) * 0.755)
	cy := int(float64(b.Dy()) * 0.745)
	rad := int(float64(b.Dx()) * 0.075)
	if rad < 3 {
		rad = 3
	}
	muted := color.NRGBA{R: 148, G: 163, B: 184, A: 255}
	for y := cy - rad; y <= cy+rad; y++ {
		for x := cx - rad; x <= cx+rad; x++ {
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy <= rad*rad && image.Pt(x, y).In(b) {
				dst.SetNRGBA(x, y, muted)
			}
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return srcPNG
	}
	return out.Bytes()
}
