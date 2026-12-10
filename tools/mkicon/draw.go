package main

import "image/color"

// The icon is drawn from the geometry of assets/icono/leapedge-*.svg (a
// 32x32 viewBox): a monitor outline with a filled mouse inside, whose two
// buttons are split by a gap. Every shape is filled analytically and each
// pixel is supersampled, so small sizes keep smooth edges.

const (
	units    = 32.0 // side of the SVG viewBox
	stroke   = 2.6  // stroke-width in the SVG
	half     = stroke / 2
	subSteps = 8 // supersampling per pixel side
)

var (
	colorOn  = color.RGBA{0x2F, 0x6F, 0xE4, 0xFF} // activado
	colorOff = color.RGBA{0x8C, 0x8C, 0x8C, 0xFF} // desactivado
)

// inside reports whether the point (x, y), in SVG units, is painted.
func inside(x, y float64) bool {
	// Monitor: <rect x="2" y="3" width="28" height="20" rx="3"> stroked.
	if inRoundRect(x, y, 2-half, 3-half, 30+half, 23+half, 3+half) &&
		!inRoundRect(x, y, 2+half, 3+half, 30-half, 23-half, 3-half) {
		return true
	}
	// Stand: <line x1="16" y1="23" x2="16" y2="27"> (butt caps).
	if x >= 16-half && x <= 16+half && y >= 23 && y <= 27 {
		return true
	}
	// Base: <line x1="11" y1="28" x2="21" y2="28" stroke-linecap="round">.
	if inCapsule(x, y, 11, 21, 28, half) {
		return true
	}
	// Mouse: <rect x="11" y="6" width="10" height="14" rx="5"> filled, minus
	// the gap between the buttons: <rect x="15.35" y="5" width="1.3" height="6">.
	if inRoundRect(x, y, 11, 6, 21, 20, 5) && !(x >= 15.35 && x <= 16.65 && y >= 5 && y <= 11) {
		return true
	}
	return false
}

func inRoundRect(x, y, x0, y0, x1, y1, r float64) bool {
	if x < x0 || x > x1 || y < y0 || y > y1 {
		return false
	}
	cx, cy := clamp(x, x0+r, x1-r), clamp(y, y0+r, y1-r)
	return (x-cx)*(x-cx)+(y-cy)*(y-cy) <= r*r
}

// inCapsule: within r of the horizontal segment from (x0, y) to (x1, y).
func inCapsule(x, y, x0, x1, cy, r float64) bool {
	cx := clamp(x, x0, x1)
	return (x-cx)*(x-cx)+(y-cy)*(y-cy) <= r*r
}

func clamp(v, lo, hi float64) float64 {
	return max(lo, min(v, hi))
}

// draw returns the icon at size x size pixels: RGB is c everywhere and the
// alpha is the covered fraction of each pixel (straight, not premultiplied).
func draw(size int, c color.RGBA) []color.NRGBA {
	px := make([]color.NRGBA, size*size)
	scale := units / float64(size)
	for py := range size {
		for pxX := range size {
			hits := 0
			for sy := range subSteps {
				for sx := range subSteps {
					x := (float64(pxX) + (float64(sx)+0.5)/subSteps) * scale
					y := (float64(py) + (float64(sy)+0.5)/subSteps) * scale
					if inside(x, y) {
						hits++
					}
				}
			}
			a := (hits*255 + subSteps*subSteps/2) / (subSteps * subSteps)
			px[py*size+pxX] = color.NRGBA{c.R, c.G, c.B, uint8(a)}
		}
	}
	return px
}
