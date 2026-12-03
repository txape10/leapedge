package source

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/txape10/leapedge/internal/edge"
)

// PollDeps are what Poll reads from the system. Only Cursor and Monitors are
// required.
type PollDeps struct {
	// Cursor returns the pointer position, or ok false when it cannot be read
	// (for example while the lock screen or a UAC prompt is up).
	Cursor func() (x, y int, ok bool)
	// Buttons reports whether a mouse button is down. nil means never.
	Buttons func() bool
	// Monitors returns the monitor rectangles in the same coordinates as Cursor.
	Monitors func() ([]edge.Rect, error)
	// Enabled is the on/off switch. nil means always on.
	Enabled func() bool
	Every   time.Duration // between reads; default 50 ms
	Refresh time.Duration // between monitor listings; default 1 s
}

// minForcedRefresh limits the extra monitor listings asked by a pointer that
// is outside every known monitor (a monitor was probably added or moved).
const minForcedRefresh = 200 * time.Millisecond

// Poll reads the pointer every d.Every and sends the same events a session of
// the GNOME extension would: KindMonitors first and whenever the layout
// changes, KindSample only when the sample changes (the service keeps the last
// one for its dwell timer), one KindLost per stretch in which the pointer is
// outside every monitor or cannot be read, and KindDisconnected when the switch
// goes off. It returns nil when ctx ends.
func Poll(ctx context.Context, d PollDeps, out chan<- Event) error {
	if d.Every <= 0 {
		d.Every = 50 * time.Millisecond
	}
	if d.Refresh <= 0 {
		d.Refresh = time.Second
	}
	p := &poller{d: d, ctx: ctx, out: out}
	ticker := time.NewTicker(d.Every)
	defer ticker.Stop()
	for {
		if !p.step() {
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

type poller struct {
	d   PollDeps
	ctx context.Context
	out chan<- Event

	on        bool // KindMonitors sent and not followed by KindDisconnected
	monitors  []edge.Rect
	listedAt  time.Time
	forceList bool // the pointer left the known monitors: list them again soon
	listErr   bool // the last listing failed: lost until one works
	lost      bool // KindLost sent for the current stretch
	last      edge.Sample
	haveLast  bool
}

// step does one read. It returns false when ctx ended.
func (p *poller) step() bool {
	if p.d.Enabled != nil && !p.d.Enabled() {
		if !p.on {
			return true
		}
		p.on, p.monitors, p.haveLast, p.lost, p.listErr = false, nil, false, false, false
		return p.send(Event{Kind: KindDisconnected})
	}

	since := time.Since(p.listedAt)
	retry := p.forceList || p.listErr
	if (!p.on && !p.listErr) || since >= p.d.Refresh || (retry && since >= minForcedRefresh) {
		p.forceList = false
		p.listedAt = time.Now()
		ms, err := p.d.Monitors()
		ms = cleanMonitors(ms)
		p.listErr = err != nil || len(ms) == 0
		if p.listErr {
			return p.markLost()
		}
		if !p.on || !slices.Equal(ms, p.monitors) {
			p.on, p.monitors, p.lost, p.haveLast = true, ms, false, false
			if !p.send(Event{Kind: KindMonitors, Monitors: slices.Clone(ms)}) {
				return false
			}
		}
	}

	if p.listErr {
		return p.markLost()
	}

	x, y, ok := p.d.Cursor()
	if !ok {
		return p.markLost()
	}
	if !insideAny(p.monitors, x, y) {
		p.forceList = true
		return p.markLost()
	}
	s := edge.Sample{X: x, Y: y, Pressed: p.d.Buttons != nil && p.d.Buttons()}
	p.lost = false
	if p.haveLast && s == p.last {
		return true
	}
	p.last, p.haveLast = s, true
	return p.send(Event{Kind: KindSample, Sample: s})
}

func (p *poller) send(ev Event) bool {
	select {
	case p.out <- ev:
		return true
	case <-p.ctx.Done():
		return false
	}
}

// markLost forgets the last sample and sends one KindLost per stretch.
func (p *poller) markLost() bool {
	p.haveLast = false
	if p.lost {
		return true
	}
	p.lost = true
	return p.send(Event{Kind: KindLost})
}

// cleanMonitors drops empty rectangles, sorts them so that a different listing
// order is not taken for a change, and keeps at most MaxMonitors, as the
// protocol of the extension does.
func cleanMonitors(ms []edge.Rect) []edge.Rect {
	out := make([]edge.Rect, 0, len(ms))
	for _, m := range ms {
		if m.W > 0 && m.H > 0 {
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(a, b edge.Rect) int {
		return cmp.Or(cmp.Compare(a.X, b.X), cmp.Compare(a.Y, b.Y), cmp.Compare(a.W, b.W), cmp.Compare(a.H, b.H))
	})
	if len(out) > MaxMonitors {
		out = out[:MaxMonitors]
	}
	return out
}
