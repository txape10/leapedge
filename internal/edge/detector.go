package edge

import "time"

// Sample is one pointer reading.
type Sample struct {
	X, Y    int
	Pressed bool // any mouse button down
}

// Params configures a Detector.
type Params struct {
	Dwell    time.Duration // how long the pointer must rest on the edge
	Cooldown time.Duration // quiet time after a jump
	Margin   int           // corner margin, in pixels
	Mapped   Sides         // sides that lead somewhere; the others are ignored
}

// Detector fires when the pointer rests on a mapped outer edge for Dwell.
//
// It is armed only after a sample away from every mapped edge, so a pointer
// that starts on the edge, or comes back to it by itself, never fires. A
// pressed button disarms it (dragging against the edge must not jump). A
// dwell begun during the cooldown counts from the end of the cooldown.
//
// On a corner (only possible with a corner margin of 0) the lowest side wins,
// so sliding from the corner onto the other side restarts the dwell.
//
// A Detector is not safe for concurrent use.
type Detector struct {
	p        Params
	monitors []Rect

	armed         bool
	tracking      bool
	side          Side
	since         time.Time
	cooldownUntil time.Time
}

// NewDetector returns a disarmed Detector.
func NewDetector(p Params) *Detector { return &Detector{p: p} }

// SetMonitors replaces the monitor layout. Any dwell in progress restarts.
func (d *Detector) SetMonitors(monitors []Rect) {
	d.monitors = append([]Rect(nil), monitors...)
	d.tracking = false
	d.armed = false
}

// Disarm forgets the pointer position: the next jump needs a sample away from
// every mapped edge first. The cooldown is kept.
func (d *Detector) Disarm() { d.armed, d.tracking = false, false }

// SetParams replaces the parameters (for example when the edges change). It
// disarms, so the pointer has to leave the edge and come back; the cooldown
// after the last jump and the monitors are kept.
func (d *Detector) SetParams(p Params) {
	d.p = p
	d.Disarm()
}

// Update feeds one sample taken at now. It returns the side to jump through
// when the dwell has elapsed. Calling it again with the same sample at the
// time given by Deadline is how a dwell without movement completes.
func (d *Detector) Update(s Sample, now time.Time) (Side, bool) {
	if s.Pressed {
		d.armed, d.tracking = false, false
		return 0, false
	}
	sides := Locate(d.monitors, s.X, s.Y, d.p.Margin) & d.p.Mapped
	side, onEdge := sides.First()
	if !onEdge {
		d.armed, d.tracking = true, false
		return 0, false
	}
	if !d.armed {
		d.tracking = false
		return 0, false
	}
	if !d.tracking || d.side != side {
		// Arriving during the cooldown is fine: the dwell then counts from the
		// end of the cooldown, so Deadline always says when to look again.
		d.tracking, d.side, d.since = true, side, now
		if d.since.Before(d.cooldownUntil) {
			d.since = d.cooldownUntil
		}
	}
	if now.Sub(d.since) < d.p.Dwell {
		return 0, false
	}
	d.armed, d.tracking = false, false
	d.cooldownUntil = now.Add(d.p.Cooldown)
	return side, true
}

// Deadline returns when Update should be called again with the last sample, if
// a dwell is in progress.
func (d *Detector) Deadline() (time.Time, bool) {
	if !d.tracking {
		return time.Time{}, false
	}
	return d.since.Add(d.p.Dwell), true
}
