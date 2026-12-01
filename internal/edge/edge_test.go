package edge

import (
	"testing"
	"time"
)

var (
	single   = []Rect{{0, 0, 1920, 1080}}
	twoWide  = []Rect{{0, 0, 1920, 1080}, {1920, 0, 1920, 1080}}     // Windows laptop: two monitors side by side
	stepped  = []Rect{{0, 0, 1000, 1000}, {1000, 200, 1000, 500}}    // second monitor shorter and lower
	negative = []Rect{{-1920, -200, 1920, 1080}, {0, 0, 1920, 1080}} // left monitor is offset and negative
)

func TestLocate(t *testing.T) {
	tests := []struct {
		name     string
		monitors []Rect
		x, y     int
		margin   int
		want     []Side
	}{
		{"middle of the screen", single, 960, 540, 40, nil},
		{"left edge", single, 0, 540, 40, []Side{Left}},
		{"right edge", single, 1919, 540, 40, []Side{Right}},
		{"top edge", single, 960, 0, 40, []Side{Top}},
		{"bottom edge", single, 960, 1079, 40, []Side{Bottom}},
		{"one pixel in is not the edge", single, 1, 540, 40, nil},
		{"top-left corner is excluded by the margin", single, 0, 10, 40, nil},
		{"bottom-right corner is excluded by the margin", single, 1919, 1075, 40, nil},
		{"just outside the corner margin", single, 0, 40, 40, []Side{Left}},
		{"corner pixel with margin 0 touches two sides", single, 0, 0, 0, []Side{Left, Top}},
		{"outside every monitor", single, 5000, 5, 40, nil},
		{"seam between two monitors", twoWide, 1919, 540, 40, nil},
		{"other side of the seam", twoWide, 1920, 540, 40, nil},
		{"outer left of the pair", twoWide, 0, 540, 40, []Side{Left}},
		{"outer right of the pair", twoWide, 3839, 540, 40, []Side{Right}},
		{"top of the right monitor of the pair", twoWide, 2500, 0, 40, []Side{Top}},
		{"step: right edge of the taller monitor beside the shorter one", stepped, 999, 100, 40, nil},
		{"step: top of the shorter monitor is not an edge", stepped, 1500, 200, 40, nil},
		{"step: bottom of the shorter monitor is not an edge", stepped, 1500, 699, 40, nil},
		{"step: outer right of the shorter monitor", stepped, 1999, 450, 40, []Side{Right}},
		{"step: bottom of the taller monitor", stepped, 500, 999, 40, []Side{Bottom}},
		{"negative: outer left", negative, -1920, 300, 40, []Side{Left}},
		{"negative: top of the offset monitor", negative, -1000, -200, 40, []Side{Top}},
		{"negative: seam", negative, -1, 500, 40, nil},
		{"negative: outer right", negative, 1919, 500, 40, []Side{Right}},
		{"stacked vertically: seam", []Rect{{0, 0, 1920, 1080}, {0, 1080, 1920, 1080}}, 960, 1079, 40, nil},
		{"stacked vertically: outer bottom", []Rect{{0, 0, 1920, 1080}, {0, 1080, 1920, 1080}}, 960, 2159, 40, []Side{Bottom}},
		{"mirrored monitors share the edges", []Rect{{0, 0, 1920, 1080}, {0, 0, 1920, 1080}}, 0, 540, 40, []Side{Left}},
		{"gap between monitors: left monitor's right side is not the extreme", []Rect{{0, 0, 1000, 1000}, {1200, 0, 1000, 1000}}, 999, 500, 40, nil},
		{"margin larger than half the monitor excludes the whole side", single, 0, 540, 600, nil},
		{"negative margin acts as zero", single, 0, 0, -5, []Side{Left, Top}},
		{"empty layout", nil, 0, 0, 40, nil},
		{"monitor without size is ignored", []Rect{{0, 0, 0, 0}}, 0, 0, 40, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var want Sides
			for _, s := range tt.want {
				want |= s.Bit()
			}
			if got := Locate(tt.monitors, tt.x, tt.y, tt.margin); got != want {
				t.Errorf("Locate = %04b, want %04b", got, want)
			}
		})
	}
}

// --- detector ---

var t0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func at(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }

func newTestDetector(mapped ...Side) *Detector {
	var m Sides
	for _, s := range mapped {
		m |= s.Bit()
	}
	d := NewDetector(Params{Dwell: 350 * time.Millisecond, Cooldown: 1500 * time.Millisecond, Margin: 40, Mapped: m})
	d.SetMonitors(single)
	return d
}

var (
	inMiddle = Sample{X: 960, Y: 540}
	onLeft   = Sample{X: 0, Y: 540}
	onTop    = Sample{X: 960, Y: 0}
)

func mustNotFire(t *testing.T, d *Detector, s Sample, ms int) {
	t.Helper()
	if side, fired := d.Update(s, at(ms)); fired {
		t.Fatalf("fired %v at %d ms, want nothing", side, ms)
	}
}

func TestFiresAfterExactlyTheDwell(t *testing.T) {
	d := newTestDetector(Left)
	mustNotFire(t, d, inMiddle, 0)
	mustNotFire(t, d, onLeft, 100)
	mustNotFire(t, d, onLeft, 449) // 349 ms on the edge
	side, fired := d.Update(onLeft, at(450))
	if !fired || side != Left {
		t.Fatalf("got (%v, %v), want (Left, true) after 350 ms", side, fired)
	}
}

func TestDeadlineCompletesADwellWithoutMovement(t *testing.T) {
	d := newTestDetector(Left)
	mustNotFire(t, d, inMiddle, 0)
	mustNotFire(t, d, onLeft, 100)
	deadline, ok := d.Deadline()
	if !ok || !deadline.Equal(at(450)) {
		t.Fatalf("deadline (%v, %v), want 450 ms", deadline, ok)
	}
	if side, fired := d.Update(onLeft, deadline); !fired || side != Left {
		t.Errorf("no jump at the deadline: (%v, %v)", side, fired)
	}
	if _, ok := d.Deadline(); ok {
		t.Error("deadline still set after firing")
	}
}

func TestLeavingTheEdgeCancels(t *testing.T) {
	d := newTestDetector(Left)
	mustNotFire(t, d, inMiddle, 0)
	mustNotFire(t, d, onLeft, 100)
	mustNotFire(t, d, inMiddle, 300)
	mustNotFire(t, d, onLeft, 350) // a new dwell starts here
	mustNotFire(t, d, onLeft, 600) // only 250 ms
	if _, fired := d.Update(onLeft, at(700)); !fired {
		t.Error("the second dwell never completed")
	}
}

func TestStartingOnTheEdgeNeverFires(t *testing.T) {
	d := newTestDetector(Left)
	mustNotFire(t, d, onLeft, 0)
	mustNotFire(t, d, onLeft, 5000)
	if _, ok := d.Deadline(); ok {
		t.Error("a disarmed detector has a deadline")
	}
	mustNotFire(t, d, inMiddle, 5100)
	mustNotFire(t, d, onLeft, 5200)
	if _, fired := d.Update(onLeft, at(5550)); !fired {
		t.Error("did not fire after leaving and coming back")
	}
}

func TestPressedButtonBlocksAndDisarms(t *testing.T) {
	d := newTestDetector(Left)
	mustNotFire(t, d, inMiddle, 0)
	dragging := Sample{X: 0, Y: 540, Pressed: true}
	mustNotFire(t, d, dragging, 100)
	mustNotFire(t, d, dragging, 1000)
	mustNotFire(t, d, onLeft, 1100) // released, still on the edge: stays disarmed
	mustNotFire(t, d, onLeft, 3000)
	mustNotFire(t, d, inMiddle, 3100) // leaving rearms
	mustNotFire(t, d, onLeft, 3200)
	if _, fired := d.Update(onLeft, at(3550)); !fired {
		t.Error("did not fire after rearming")
	}
}

func TestPressingInTheMiddleAlsoDisarms(t *testing.T) {
	d := newTestDetector(Left)
	mustNotFire(t, d, inMiddle, 0)
	mustNotFire(t, d, Sample{X: 960, Y: 540, Pressed: true}, 50)
	mustNotFire(t, d, onLeft, 100) // moved to the edge with the button released, no off-edge sample in between
	mustNotFire(t, d, onLeft, 2000)
}

func TestCooldownIgnoresTheEdge(t *testing.T) {
	d := newTestDetector(Left)
	mustNotFire(t, d, inMiddle, 0)
	mustNotFire(t, d, onLeft, 10)
	if _, fired := d.Update(onLeft, at(360)); !fired {
		t.Fatal("first jump did not happen")
	}
	mustNotFire(t, d, inMiddle, 400) // back in the middle, armed again
	mustNotFire(t, d, onLeft, 500)   // inside the cooldown (until 1860)
	mustNotFire(t, d, onLeft, 1800)  // still inside
	mustNotFire(t, d, onLeft, 1900)  // cooldown over: the dwell starts now
	if _, fired := d.Update(onLeft, at(2250)); !fired {
		t.Error("no jump 350 ms after the cooldown ended")
	}
}

func TestEdgeReachedDuringCooldownFiresWhenItEndsEvenWithoutMovement(t *testing.T) {
	d := newTestDetector(Left)
	mustNotFire(t, d, inMiddle, 0)
	mustNotFire(t, d, onLeft, 10)
	if _, fired := d.Update(onLeft, at(360)); !fired { // cooldown until 1860
		t.Fatal("first jump did not happen")
	}
	mustNotFire(t, d, inMiddle, 400)
	mustNotFire(t, d, onLeft, 500) // arrives inside the cooldown and stays still
	deadline, ok := d.Deadline()
	if !ok || !deadline.Equal(at(2210)) { // cooldown end + dwell
		t.Fatalf("deadline (%v, %v), want 2210 ms", deadline, ok)
	}
	mustNotFire(t, d, onLeft, 2209)
	if _, fired := d.Update(onLeft, deadline); !fired {
		t.Error("did not fire at the deadline")
	}
}

func TestOnlyMappedSidesCount(t *testing.T) {
	d := newTestDetector(Left)
	mustNotFire(t, d, inMiddle, 0)
	mustNotFire(t, d, onTop, 10)
	mustNotFire(t, d, onTop, 2000)
	d = newTestDetector(Top, Left)
	mustNotFire(t, d, inMiddle, 0)
	mustNotFire(t, d, onTop, 10)
	if side, fired := d.Update(onTop, at(400)); !fired || side != Top {
		t.Errorf("got (%v, %v), want (Top, true)", side, fired)
	}
}

func TestChangingSideRestartsTheDwell(t *testing.T) {
	d := newTestDetector(Left, Top)
	mustNotFire(t, d, inMiddle, 0)
	mustNotFire(t, d, onLeft, 10)
	mustNotFire(t, d, onTop, 300) // slid to another mapped edge without a gap sample
	mustNotFire(t, d, onTop, 600) // 300 ms on top
	if side, fired := d.Update(onTop, at(650)); !fired || side != Top {
		t.Errorf("got (%v, %v), want (Top, true) 350 ms after the move", side, fired)
	}
}

func TestSetMonitorsDisarmsAndRestarts(t *testing.T) {
	d := newTestDetector(Left)
	mustNotFire(t, d, inMiddle, 0)
	mustNotFire(t, d, onLeft, 10)
	d.SetMonitors(twoWide)
	mustNotFire(t, d, onLeft, 400) // disarmed by the layout change
	if _, ok := d.Deadline(); ok {
		t.Error("deadline kept after a layout change")
	}
}

// A sample outside every monitor counts as "away from the edge" and arms the
// detector: the pointer is plainly not resting on an edge.
func TestSampleOutsideEveryMonitorArmsTheDetector(t *testing.T) {
	d := newTestDetector(Left)
	mustNotFire(t, d, Sample{X: -50, Y: 540}, 0) // not inside any monitor: counts as "away from the edge"
	mustNotFire(t, d, onLeft, 10)
	if _, fired := d.Update(onLeft, at(400)); !fired {
		t.Error("a sample off the desktop should have armed the detector")
	}
}

func TestSideNames(t *testing.T) {
	for s, want := range map[Side]string{Left: "left", Right: "right", Top: "top", Bottom: "bottom", NumSides: "unknown"} {
		if s.String() != want {
			t.Errorf("%d: %q, want %q", s, s.String(), want)
		}
	}
}

func TestDisarmStopsTheDwellAndNeedsALeaveToRearm(t *testing.T) {
	d := newTestDetector(Left)
	mustNotFire(t, d, inMiddle, 0)
	mustNotFire(t, d, onLeft, 10)
	d.Disarm()
	if _, ok := d.Deadline(); ok {
		t.Error("deadline kept after Disarm")
	}
	mustNotFire(t, d, onLeft, 400) // still on the edge, but disarmed
	mustNotFire(t, d, onLeft, 3000)
	mustNotFire(t, d, inMiddle, 3100)
	mustNotFire(t, d, onLeft, 3200)
	if _, fired := d.Update(onLeft, at(3550)); !fired {
		t.Error("did not fire after leaving and coming back")
	}
}

func TestDisarmKeepsTheCooldown(t *testing.T) {
	d := newTestDetector(Left)
	mustNotFire(t, d, inMiddle, 0)
	mustNotFire(t, d, onLeft, 10)
	if _, fired := d.Update(onLeft, at(360)); !fired { // cooldown until 1860
		t.Fatal("no jump")
	}
	d.Disarm()
	mustNotFire(t, d, inMiddle, 400)
	mustNotFire(t, d, onLeft, 500)
	mustNotFire(t, d, onLeft, 1800)
	if _, fired := d.Update(onLeft, at(2210)); !fired {
		t.Error("no jump when the cooldown plus the dwell had passed")
	}
}

func TestSetParamsDisarmsKeepsTheCooldownAndUsesTheNewSides(t *testing.T) {
	d := newTestDetector(Left)
	mustNotFire(t, d, inMiddle, 0)
	mustNotFire(t, d, onLeft, 10)
	if _, fired := d.Update(onLeft, at(360)); !fired { // cooldown until 1860
		t.Fatal("no jump")
	}
	d.SetParams(Params{Dwell: 350 * time.Millisecond, Cooldown: 1500 * time.Millisecond, Margin: 40, Mapped: Left.Bit() | Top.Bit()})
	mustNotFire(t, d, onLeft, 3000) // disarmed: staying on the edge is not enough
	mustNotFire(t, d, inMiddle, 3100)
	mustNotFire(t, d, onTop, 3200)
	if side, fired := d.Update(onTop, at(3560)); !fired || side != Top {
		t.Errorf("got (%v, %v), want a jump through the new top edge", side, fired)
	}

	d = newTestDetector(Left)
	mustNotFire(t, d, inMiddle, 0)
	mustNotFire(t, d, onLeft, 10)
	d.Update(onLeft, at(360))
	d.SetParams(Params{Dwell: 350 * time.Millisecond, Cooldown: 1500 * time.Millisecond, Margin: 40, Mapped: Top.Bit()})
	mustNotFire(t, d, inMiddle, 400)
	mustNotFire(t, d, onTop, 500)
	mustNotFire(t, d, onTop, 1800) // still in the cooldown
	if _, fired := d.Update(onTop, at(2210)); !fired {
		t.Error("no jump once the old cooldown and the dwell had passed")
	}
}
