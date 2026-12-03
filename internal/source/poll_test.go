package source

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/txape10/leapedge/internal/edge"
)

var (
	laptop   = edge.Rect{X: 0, Y: 0, W: 1920, H: 1080}
	external = edge.Rect{X: 1920, Y: 0, W: 2560, H: 1440}
)

// fakeDesk is the system seen by Poll; tests change it while Poll runs.
type fakeDesk struct {
	mu       sync.Mutex
	x, y     int
	ok       bool
	pressed  bool
	monitors []edge.Rect
	monErr   error
	enabled  bool
	listings int
}

func (f *fakeDesk) set(fn func(*fakeDesk)) { f.mu.Lock(); fn(f); f.mu.Unlock() }

func (f *fakeDesk) deps() PollDeps {
	return PollDeps{
		Cursor:  func() (int, int, bool) { f.mu.Lock(); defer f.mu.Unlock(); return f.x, f.y, f.ok },
		Buttons: func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.pressed },
		Monitors: func() ([]edge.Rect, error) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.listings++
			return slices.Clone(f.monitors), f.monErr
		},
		Enabled: func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.enabled },
	}
}

type pollRun struct {
	events chan Event
	cancel context.CancelFunc
	done   chan error
}

func startPoll(t *testing.T, f *fakeDesk) *pollRun {
	ctx, cancel := context.WithCancel(context.Background())
	r := &pollRun{events: make(chan Event, 64), cancel: cancel, done: make(chan error, 1)}
	go func() { r.done <- Poll(ctx, f.deps(), r.events) }()
	return r
}

// after lets time pass and returns the events sent meanwhile.
func (r *pollRun) after(d time.Duration) []Event {
	time.Sleep(d)
	synctest.Wait()
	var evs []Event
	for {
		select {
		case ev := <-r.events:
			evs = append(evs, ev)
		default:
			return evs
		}
	}
}

func (r *pollRun) stop(t *testing.T) {
	t.Helper()
	r.cancel()
	if err := <-r.done; err != nil {
		t.Fatalf("Poll: %v", err)
	}
}

func kinds(evs []Event) []Kind {
	var k []Kind
	for _, e := range evs {
		k = append(k, e.Kind)
	}
	return k
}

func newDesk() *fakeDesk {
	return &fakeDesk{x: 100, y: 100, ok: true, monitors: []edge.Rect{external, laptop}, enabled: true}
}

func TestPollFirstMonitorsThenOneSample(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDesk()
		r := startPoll(t, f)
		evs := r.after(time.Second)
		if !slices.Equal(kinds(evs), []Kind{KindMonitors, KindSample}) {
			t.Fatalf("events %v, want monitors and one sample (the pointer did not move)", kinds(evs))
		}
		if !slices.Equal(evs[0].Monitors, []edge.Rect{laptop, external}) {
			t.Errorf("monitors %v, want them sorted", evs[0].Monitors)
		}
		if evs[1].Sample != (edge.Sample{X: 100, Y: 100}) {
			t.Errorf("sample %+v", evs[1].Sample)
		}
		f.set(func(f *fakeDesk) { f.x, f.pressed = 4479, true })
		evs = r.after(100 * time.Millisecond)
		if len(evs) != 1 || evs[0].Sample != (edge.Sample{X: 4479, Y: 100, Pressed: true}) {
			t.Errorf("after moving: %+v", evs)
		}
		r.stop(t)
	})
}

func TestPollOneLostPerStretch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDesk()
		r := startPoll(t, f)
		r.after(100 * time.Millisecond)
		f.set(func(f *fakeDesk) { f.ok = false }) // lock screen
		if got := kinds(r.after(2 * time.Second)); !slices.Equal(got, []Kind{KindLost}) {
			t.Fatalf("unreadable cursor: %v, want one lost", got)
		}
		f.set(func(f *fakeDesk) { f.ok = true })
		if got := kinds(r.after(100 * time.Millisecond)); !slices.Equal(got, []Kind{KindSample}) {
			t.Fatalf("back: %v, want the same sample again", got)
		}
		f.set(func(f *fakeDesk) { f.x = -50 }) // outside every monitor
		if got := kinds(r.after(2 * time.Second)); !slices.Equal(got, []Kind{KindLost}) {
			t.Fatalf("outside: %v, want one lost", got)
		}
		r.stop(t)
	})
}

func TestPollListsAgainSoonWhenThePointerIsOutside(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDesk()
		f.monitors = []edge.Rect{laptop}
		r := startPoll(t, f)
		r.after(100 * time.Millisecond)
		f.set(func(f *fakeDesk) { f.monitors, f.x = []edge.Rect{laptop, external}, 3000 })
		evs := r.after(300 * time.Millisecond) // well before the 1 s refresh
		if !slices.Equal(kinds(evs), []Kind{KindLost, KindMonitors, KindSample}) {
			t.Fatalf("events %v", kinds(evs))
		}
		r.stop(t)
	})
}

func TestPollMonitorChangesAndErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDesk()
		r := startPoll(t, f)
		r.after(100 * time.Millisecond)
		f.set(func(f *fakeDesk) { f.monitors = []edge.Rect{laptop, external} }) // same, other order
		if got := r.after(1500 * time.Millisecond); len(got) != 0 {
			t.Fatalf("same layout in another order: %v", kinds(got))
		}
		f.set(func(f *fakeDesk) { f.monitors = []edge.Rect{laptop} }) // external unplugged
		if got := kinds(r.after(1100 * time.Millisecond)); !slices.Equal(got, []Kind{KindMonitors, KindSample}) {
			t.Fatalf("new layout: %v", got)
		}
		f.set(func(f *fakeDesk) { f.monErr = errors.New("boom") })
		if got := kinds(r.after(3 * time.Second)); !slices.Equal(got, []Kind{KindLost}) {
			t.Fatalf("listing error: %v, want one lost", got)
		}
		f.set(func(f *fakeDesk) { f.listings = 0 })
		r.after(time.Second)
		if f.listings > 6 {
			t.Errorf("%d listings in 1 s while failing, want at most 5", f.listings)
		}
		f.set(func(f *fakeDesk) { f.monErr = nil })
		if got := kinds(r.after(300 * time.Millisecond)); !slices.Equal(got, []Kind{KindSample}) {
			t.Fatalf("listing works again: %v, want the sample back", got)
		}
		r.stop(t)
	})
}

func TestPollSwitch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDesk()
		f.enabled = false
		r := startPoll(t, f)
		if got := r.after(time.Second); len(got) != 0 {
			t.Fatalf("switched off: %v", kinds(got))
		}
		if f.listings != 0 {
			t.Errorf("monitors listed while off: %d", f.listings)
		}
		f.set(func(f *fakeDesk) { f.enabled = true })
		if got := kinds(r.after(100 * time.Millisecond)); !slices.Equal(got, []Kind{KindMonitors, KindSample}) {
			t.Fatalf("on: %v", got)
		}
		f.set(func(f *fakeDesk) { f.enabled = false })
		if got := kinds(r.after(time.Second)); !slices.Equal(got, []Kind{KindDisconnected}) {
			t.Fatalf("off: %v", got)
		}
		f.set(func(f *fakeDesk) { f.enabled = true })
		if got := kinds(r.after(100 * time.Millisecond)); !slices.Equal(got, []Kind{KindMonitors, KindSample}) {
			t.Fatalf("on again: %v", got)
		}
		r.stop(t)
	})
}

func TestPollStopsWithABlockedConsumer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDesk()
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- Poll(ctx, f.deps(), make(chan Event)) }() // nobody reads
		time.Sleep(time.Second)
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}

func TestCleanMonitors(t *testing.T) {
	in := []edge.Rect{external, {X: 5, W: 0, H: 10}, laptop}
	for i := 0; i < 10; i++ {
		in = append(in, edge.Rect{X: 10000 + i, W: 1, H: 1})
	}
	got := cleanMonitors(in)
	if len(got) != MaxMonitors || got[0] != laptop || got[1] != external {
		t.Errorf("got %v", got)
	}
}
