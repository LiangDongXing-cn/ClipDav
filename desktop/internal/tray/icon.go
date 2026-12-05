package tray

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"

	"clipdav/internal/syncer"
)

func stateColor(state syncer.State) color.NRGBA {
	switch state {
	case syncer.StateConnected:
		return color.NRGBA{R: 0x25, G: 0x63, B: 0xEB, A: 0xFF}
	case syncer.StateSyncing:
		return color.NRGBA{R: 0x0D, G: 0x94, B: 0x88, A: 0xFF}
	case syncer.StatePaused, syncer.StateUnconfigured:
		return color.NRGBA{R: 0x6B, G: 0x72, B: 0x80, A: 0xFF}
	case syncer.StateError:
		return color.NRGBA{R: 0xDC, G: 0x26, B: 0x26, A: 0xFF}
	default:
		return color.NRGBA{R: 0x25, G: 0x63, B: 0xEB, A: 0xFF}
	}
}

func insideRoundRect(x, y, x0, y0, x1, y1, r float64) bool {
	if x < x0 || x > x1 || y < y0 || y > y1 {
		return false
	}
	cx, cy := x, y
	if x < x0+r {
		cx = x0 + r
	} else if x > x1-r {
		cx = x1 - r
	}
	if y < y0+r {
		cy = y0 + r
	} else if y > y1-r {
		cy = y1 - r
	}
	dx := x - cx
	dy := y - cy
	return dx*dx+dy*dy <= r*r
}

// RenderImage renders the unified rounded-square ClipDav clipboard icon at size x size.
func RenderImage(size int, bg color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	if size <= 0 {
		return img
	}

	const sub = 4
	const invSubSamples = 1.0 / float64(sub*sub)
	fs := float64(size)

	// Map Android 72x72 safe-zone box [18..90] onto [0.04..0.96] of the icon canvas.
	toAndroid := func(px, py float64) (float64, float64) {
		nx := px / fs
		ny := py / fs
		ax := 18.0 + ((nx-0.04)/0.92)*72.0
		ay := 18.0 + ((ny-0.04)/0.92)*72.0
		return ax, ay
	}

	badgeR := 0.20 * fs
	badgeMin := 0.04 * fs
	badgeMax := 0.96 * fs

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var bgCov, fgCov float64
			for sy := 0; sy < sub; sy++ {
				py := float64(y) + (float64(sy)+0.5)/float64(sub)
				for sx := 0; sx < sub; sx++ {
					px := float64(x) + (float64(sx)+0.5)/float64(sub)
					if !insideRoundRect(px, py, badgeMin, badgeMin, badgeMax, badgeMax, badgeR) {
						continue
					}
					bgCov += invSubSamples

					ax, ay := toAndroid(px, py)
					inOuter := insideRoundRect(ax, ay, 33, 34, 75, 78, 5)
					inInner := insideRoundRect(ax, ay, 37.5, 38.5, 70.5, 73.5, 2)
					inTopGap := ax >= 41 && ax <= 67 && ay >= 29 && ay <= 42
					inFrame := inOuter && !inInner && !inTopGap

					inClip := insideRoundRect(ax, ay, 43.5, 29, 64.5, 40, 3.5)
					inLine1 := insideRoundRect(ax, ay, 43, 46.5, 65, 50.5, 2)
					inLine2 := insideRoundRect(ax, ay, 43, 54.5, 65, 58.5, 2)
					inLine3 := insideRoundRect(ax, ay, 43, 62.5, 58, 66.5, 2)

					if inFrame || inClip || inLine1 || inLine2 || inLine3 {
						fgCov += invSubSamples
					}
				}
			}

			if bgCov <= 0 {
				continue
			}

			t := fgCov / bgCov
			if t > 1 {
				t = 1
			}
			r := uint8(math.Round(float64(bg.R)*(1-t) + 255*t))
			g := uint8(math.Round(float64(bg.G)*(1-t) + 255*t))
			b := uint8(math.Round(float64(bg.B)*(1-t) + 255*t))
			a := uint8(math.Round(float64(bg.A) * bgCov))
			img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: a})
		}
	}

	return img
}

func renderClipboardImage(state syncer.State) *image.NRGBA {
	return RenderImage(32, stateColor(state))
}

// RenderPNG encodes the 32x32 state icon as PNG bytes.
func RenderPNG(state syncer.State) ([]byte, error) {
	img := renderClipboardImage(state)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// RenderARGB32 returns big-endian ARGB32 pixel bytes required by org.kde.StatusNotifierItem.
func RenderARGB32(state syncer.State) (int32, int32, []byte) {
	img := renderClipboardImage(state)
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := make([]byte, w*h*4)
	idx := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.NRGBAAt(x, y)
			out[idx] = c.A
			out[idx+1] = c.R
			out[idx+2] = c.G
			out[idx+3] = c.B
			idx += 4
		}
	}
	return int32(w), int32(h), out
}
