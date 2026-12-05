package tray

import (
	"bytes"
	"image"
	"image/color"
	"image/png"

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

func renderClipboardImage(state syncer.State) *image.NRGBA {
	const size = 32
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	bg := stateColor(state)
	white := color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
	clip := color.NRGBA{R: 0xE2, G: 0xE8, B: 0xF0, A: 0xFF}

	fillRect := func(x0, y0, x1, y1 int, c color.NRGBA) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				if x >= 0 && x < size && y >= 0 && y < size {
					img.SetNRGBA(x, y, c)
				}
			}
		}
	}

	// Rounded badge background (2..30)
	for y := 2; y < size-2; y++ {
		for x := 2; x < size-2; x++ {
			// trim 2px corners
			dx := 0
			dy := 0
			if x < 5 {
				dx = 5 - x
			} else if x >= size-5 {
				dx = x - (size - 6)
			}
			if y < 5 {
				dy = 5 - y
			} else if y >= size-5 {
				dy = y - (size - 6)
			}
			if dx*dx+dy*dy <= 10 {
				img.SetNRGBA(x, y, bg)
			}
		}
	}

	// Clipboard sheet outline
	fillRect(9, 8, 23, 25, white)
	fillRect(11, 10, 21, 23, bg)
	// Top clip bar
	fillRect(12, 6, 20, 10, clip)
	// Text lines inside clipboard
	fillRect(13, 13, 19, 15, white)
	fillRect(13, 17, 19, 19, white)
	fillRect(13, 20, 17, 22, white)

	return img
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
