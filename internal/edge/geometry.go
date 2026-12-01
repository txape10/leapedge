// Package edge decides when the pointer has "pushed" against an outer edge of
// the desktop. It has no dependency on any operating system API: the platform
// code feeds it pointer samples and monitor rectangles.
package edge

// Rect is a monitor in desktop coordinates (which may be negative).
type Rect struct{ X, Y, W, H int }

// Side is one of the four sides of the desktop.
type Side int

const (
	Left Side = iota
	Right
	Top
	Bottom
	NumSides
)

func (s Side) String() string {
	switch s {
	case Left:
		return "left"
	case Right:
		return "right"
	case Top:
		return "top"
	case Bottom:
		return "bottom"
	}
	return "unknown"
}

// Sides is a set of sides.
type Sides uint8

// Bit returns the set holding only s.
func (s Side) Bit() Sides { return 1 << uint(s) }

// Has reports whether s is in the set.
func (ss Sides) Has(s Side) bool { return ss&s.Bit() != 0 }

// First returns the lowest side in the set.
func (ss Sides) First() (Side, bool) {
	for s := Left; s < NumSides; s++ {
		if ss.Has(s) {
			return s, true
		}
	}
	return 0, false
}

func (r Rect) contains(x, y int) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

// Locate returns the outer sides of the desktop the point (x, y) touches.
//
// A side counts only if the monitor holding the point has that side on the
// extreme of the whole desktop. That excludes the seam between two monitors
// and the "steps" left by monitors of different sizes. Points within margin
// pixels of a corner of their monitor are excluded too, to keep clear of hot
// corners and of the Start button. A point outside every monitor, or a
// monitor without positive size, gives the empty set.
func Locate(monitors []Rect, x, y, margin int) Sides {
	var m Rect
	var found bool
	for _, r := range monitors {
		if r.W > 0 && r.H > 0 && r.contains(x, y) {
			m, found = r, true
			break
		}
	}
	if !found {
		return 0
	}
	minX, minY, maxX, maxY := m.X, m.Y, m.X+m.W, m.Y+m.H
	for _, r := range monitors {
		if r.W <= 0 || r.H <= 0 {
			continue
		}
		minX, minY = min(minX, r.X), min(minY, r.Y)
		maxX, maxY = max(maxX, r.X+r.W), max(maxY, r.Y+r.H)
	}
	if margin < 0 {
		margin = 0
	}
	nearCornerY := y < m.Y+margin || y >= m.Y+m.H-margin // for left and right
	nearCornerX := x < m.X+margin || x >= m.X+m.W-margin // for top and bottom

	var s Sides
	if x == m.X && m.X == minX && !nearCornerY {
		s |= Left.Bit()
	}
	if x == m.X+m.W-1 && m.X+m.W == maxX && !nearCornerY {
		s |= Right.Bit()
	}
	if y == m.Y && m.Y == minY && !nearCornerX {
		s |= Top.Bit()
	}
	if y == m.Y+m.H-1 && m.Y+m.H == maxY && !nearCornerX {
		s |= Bottom.Bit()
	}
	return s
}
