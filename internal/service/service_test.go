package service

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/txape10/leapedge/internal/config"
	"github.com/txape10/leapedge/internal/edge"
	"github.com/txape10/leapedge/internal/source"
)

type harness struct {
	events  chan source.Event
	logs    *bytes.Buffer
	cancel  context.CancelFunc
	done    chan error
	mu      sync.Mutex
	calls   []int
	block   chan struct{} // when set, Switch waits for it or for ctx
	failing bool

	apply     func(config.Channels) (Params, config.Channels, error)
	announced []error
}

var monitor = edge.Rect{X: 0, Y: 0, W: 1920, H: 1080}

func newHarness(t *testing.T, diagnostic bool) *harness {
	t.Helper()
	h := &harness{events: make(chan source.Event, 16), logs: &bytes.Buffer{}, done: make(chan error, 1)}
	var channels [edge.NumSides]int
	channels[edge.Left], channels[edge.Right] = 1, 3
	p := Params{
		Detector: edge.Params{
			Dwell: 350 * time.Millisecond, Cooldown: 1500 * time.Millisecond, Margin: 40,
			Mapped: edge.Left.Bit() | edge.Right.Bit(),
		},
		Channels: channels, Diagnostic: diagnostic,
	}
	d := Deps{
		Apply: func(ch config.Channels) (Params, config.Channels, error) {
			h.mu.Lock()
			f := h.apply
			h.mu.Unlock()
			if f == nil {
				return Params{}, config.Channels{}, errors.New("no apply")
			}
			return f(ch)
		},
		Announce: func(_ config.Channels, err error) {
			h.mu.Lock()
			h.announced = append(h.announced, err)
			h.mu.Unlock()
		},
		Logger: slog.New(slog.NewTextHandler(&lockedWriter{w: h.logs, mu: &h.mu}, nil)),
		Switch: func(ctx context.Context, ch int) error {
			h.mu.Lock()
			h.calls = append(h.calls, ch)
			block, failing := h.block, h.failing
			h.mu.Unlock()
			if block != nil {
				select {
				case <-block:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			if failing {
				return errors.New("boom")
			}
			return nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	go func() { h.done <- Run(ctx, p, d, h.events) }()
	h.send(source.Event{Kind: source.KindMonitors, Monitors: []edge.Rect{monitor}})
	return h
}

type lockedWriter struct {
	w  *bytes.Buffer
	mu *sync.Mutex
}

func (l *lockedWriter) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(b)
}

func (h *harness) send(ev source.Event) { h.events <- ev; synctest.Wait() }

func (h *harness) sample(x, y int, pressed bool) {
	h.send(source.Event{Kind: source.KindSample, Sample: edge.Sample{X: x, Y: y, Pressed: pressed}})
}

func (h *harness) wait(d time.Duration) { time.Sleep(d); synctest.Wait() }

func (h *harness) jumps() []int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]int(nil), h.calls...)
}

func (h *harness) log() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.logs.String()
}

func (h *harness) stop(t *testing.T) {
	t.Helper()
	h.cancel()
	synctest.Wait()
	select {
	case err := <-h.done:
		if err != nil {
			t.Errorf("Run: %v", err)
		}
	default:
		t.Error("Run did not end after cancel")
	}
}

func equal(a, b []int) bool { return slices.Equal(a, b) }

const (
	midX, midY   = 960, 540
	leftX, leftY = 0, 531
	rightX       = 1919
)

func TestJumpsAfterExactlyTheDwellWithoutMovement(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, false)
		h.sample(midX, midY, false)
		h.sample(leftX, leftY, false) // one sample, then the pointer rests
		h.wait(349 * time.Millisecond)
		if got := h.jumps(); len(got) != 0 {
			t.Fatalf("jumped early: %v", got)
		}
		h.wait(time.Millisecond)
		if got := h.jumps(); !equal(got, []int{1}) {
			t.Fatalf("jumps %v, want [1]", got)
		}
		h.stop(t)
	})
}

func TestRightEdgeGoesToChannel3(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, false)
		h.sample(midX, midY, false)
		h.sample(rightX, midY, false)
		h.wait(350 * time.Millisecond)
		if got := h.jumps(); !equal(got, []int{3}) {
			t.Fatalf("jumps %v, want [3]", got)
		}
		h.stop(t)
	})
}

func TestLeavingTheEdgeCancels(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, false)
		h.sample(midX, midY, false)
		h.sample(leftX, leftY, false)
		h.wait(200 * time.Millisecond)
		h.sample(midX, midY, false)
		h.wait(2 * time.Second)
		if got := h.jumps(); len(got) != 0 {
			t.Errorf("jumps %v, want none", got)
		}
		h.stop(t)
	})
}

func TestPressedButtonBlocks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, false)
		h.sample(midX, midY, false)
		h.sample(leftX, leftY, true) // dragging against the edge
		h.wait(2 * time.Second)
		h.sample(leftX, leftY, false) // released, still on the edge
		h.wait(2 * time.Second)
		if got := h.jumps(); len(got) != 0 {
			t.Errorf("jumps %v, want none", got)
		}
		h.stop(t)
	})
}

func TestLostAndDisconnectedDisarm(t *testing.T) {
	for _, kind := range []source.Kind{source.KindLost, source.KindDisconnected} {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t, false)
			h.sample(midX, midY, false)
			h.sample(leftX, leftY, false)
			h.wait(100 * time.Millisecond)
			h.send(source.Event{Kind: kind})
			h.wait(2 * time.Second) // the pending dwell must not complete
			if got := h.jumps(); len(got) != 0 {
				t.Errorf("kind %d: jumps %v, want none", kind, got)
			}
			h.stop(t)
		})
	}
}

func TestCooldownBetweenJumps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, false)
		h.sample(midX, midY, false)
		h.sample(leftX, leftY, false)
		h.wait(350 * time.Millisecond) // jump 1; cooldown until +1500 ms
		h.sample(midX, midY, false)
		h.sample(leftX, leftY, false)   // back on the edge at +350 ms
		h.wait(1849 * time.Millisecond) // t = 2199 ms: cooldown (to 1850) plus the dwell not yet complete
		if got := h.jumps(); len(got) != 1 {
			t.Fatalf("second jump too early: %v", got)
		}
		h.wait(time.Millisecond) // t = 2200 ms
		if got := h.jumps(); !equal(got, []int{1, 1}) {
			t.Fatalf("jumps %v, want [1 1]", got)
		}
		h.stop(t)
	})
}

func TestSlowSwitchDoesNotBlockTheLoopAndASecondJumpIsDropped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, false)
		h.block = make(chan struct{})
		h.sample(midX, midY, false)
		h.sample(leftX, leftY, false)
		h.wait(350 * time.Millisecond) // Switch is now stuck
		h.sample(midX, midY, false)    // the loop still takes events
		h.sample(rightX, midY, false)
		h.wait(3 * time.Second) // a second dwell completes while the first order is open
		if got := h.jumps(); !equal(got, []int{1}) {
			t.Fatalf("jumps %v, want only the first", got)
		}
		if !strings.Contains(h.log(), "descartado") {
			t.Errorf("the dropped jump was not logged:\n%s", h.log())
		}
		close(h.block)
		synctest.Wait()
		if !strings.Contains(h.log(), "msg=salto ") { // the result line, not "salto descartado"
			t.Errorf("the result was not logged:\n%s", h.log())
		}
		h.stop(t)
	})
}

func TestFailedSwitchIsLoggedAndNotRetried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, false)
		h.failing = true
		h.sample(midX, midY, false)
		h.sample(leftX, leftY, false)
		h.wait(5 * time.Second)
		if got := h.jumps(); !equal(got, []int{1}) {
			t.Fatalf("jumps %v, want exactly one attempt", got)
		}
		if !strings.Contains(h.log(), "falló") || !strings.Contains(h.log(), "boom") {
			t.Errorf("failure not logged:\n%s", h.log())
		}
		// the service keeps working: leave and come back
		h.sample(midX, midY, false)
		h.sample(rightX, midY, false)
		h.wait(350 * time.Millisecond)
		if got := h.jumps(); !equal(got, []int{1, 3}) {
			t.Errorf("jumps %v, want [1 3]", got)
		}
		h.stop(t)
	})
}

func TestCancelEndsRunEvenWithASwitchInProgress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, false)
		h.block = make(chan struct{}) // never released: only ctx ends it
		h.sample(midX, midY, false)
		h.sample(leftX, leftY, false)
		h.wait(350 * time.Millisecond)
		h.stop(t)
	})
}

func TestClosedEventsChannelEndsRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, false)
		close(h.events)
		synctest.Wait()
		select {
		case err := <-h.done:
			if err != nil {
				t.Error(err)
			}
		default:
			t.Error("Run kept going after the channel closed")
		}
	})
}

func TestLogsNeverContainCoordinates(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, true)
		h.sample(midX, midY, false)
		h.sample(leftX, leftY, false) // y = 531 is unique to this sample
		h.wait(350 * time.Millisecond)
		h.sample(rightX, 777, false)
		out := h.log()
		for _, secret := range []string{"531", "777", "1919", "960"} {
			if strings.Contains(out, secret) {
				t.Errorf("log contains %q:\n%s", secret, out)
			}
		}
		h.stop(t)
	})
}

func TestDiagnosticReportsEdgeChangesOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, true)
		h.sample(midX, midY, false)
		h.sample(leftX, leftY, false)
		h.sample(leftX, leftY+1, false) // still the same edge: no new line
		h.sample(midX, midY, false)
		out := h.log()
		if strings.Count(out, "borde: left") != 1 || strings.Count(out, "borde: ninguno") != 1 {
			t.Errorf("unexpected edge lines:\n%s", out)
		}
		h.stop(t)

		quiet := newHarness(t, false)
		quiet.sample(midX, midY, false)
		quiet.sample(leftX, leftY, false)
		if strings.Contains(quiet.log(), "borde:") {
			t.Error("edge lines without diagnostic mode")
		}
		quiet.stop(t)
	})
}

func TestConnectionIsLogged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, false)
		h.send(source.Event{Kind: source.KindDisconnected})
		h.send(source.Event{Kind: source.KindMonitors, Monitors: []edge.Rect{monitor}})
		out := h.log()
		if strings.Count(out, "extensión conectada") != 2 || strings.Count(out, "extensión desconectada") != 1 {
			t.Errorf("connection lines:\n%s", out)
		}
		h.stop(t)
	})
}

func paramsWith(top int) (Params, config.Channels) {
	var channels [edge.NumSides]int
	channels[edge.Top] = top
	return Params{
		Detector: edge.Params{Dwell: 350 * time.Millisecond, Cooldown: 1500 * time.Millisecond, Margin: 40, Mapped: edge.Top.Bit()},
		Channels: channels,
	}, config.Channels{My: 3, Edges: channels}
}

func TestSetAppliesNewEdgesLive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, false)
		h.apply = func(config.Channels) (Params, config.Channels, error) {
			p, ch := paramsWith(2)
			return p, ch, nil
		}
		h.send(source.Event{Kind: source.KindSet})
		// the old left edge is gone
		h.sample(midX, midY, false)
		h.sample(leftX, leftY, false)
		h.wait(time.Second)
		if got := h.jumps(); len(got) != 0 {
			t.Fatalf("the removed edge still jumps: %v", got)
		}
		// the new top edge works
		h.sample(midX, midY, false)
		h.sample(midX, 0, false)
		h.wait(400 * time.Millisecond)
		if got := h.jumps(); !equal(got, []int{2}) {
			t.Fatalf("jumps %v, want [2]", got)
		}
		if len(h.announced) != 1 || h.announced[0] != nil {
			t.Errorf("announced %v, want one success", h.announced)
		}
		h.stop(t)
	})
}

func TestSetRefusedChangesNothingAndIsAnnounced(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, false)
		h.apply = func(config.Channels) (Params, config.Channels, error) {
			return Params{}, config.Channels{My: 3}, config.ErrBusy
		}
		h.send(source.Event{Kind: source.KindSet})
		h.sample(midX, midY, false)
		h.sample(leftX, leftY, false)
		h.wait(400 * time.Millisecond)
		if got := h.jumps(); !equal(got, []int{1}) {
			t.Fatalf("jumps %v, want the old left edge [1]", got)
		}
		if len(h.announced) != 1 || !errors.Is(h.announced[0], config.ErrBusy) {
			t.Errorf("announced %v, want ErrBusy", h.announced)
		}
		h.stop(t)
	})
}

func TestSetWithAChangedFileAdoptsTheFile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, false)
		h.apply = func(config.Channels) (Params, config.Channels, error) {
			p, ch := paramsWith(2)
			return p, ch, config.ErrChanged
		}
		h.send(source.Event{Kind: source.KindSet})
		h.sample(midX, midY, false)
		h.sample(midX, 0, false)
		h.wait(400 * time.Millisecond)
		if got := h.jumps(); !equal(got, []int{2}) {
			t.Fatalf("jumps %v, want [2]", got)
		}
		if len(h.announced) != 1 || !errors.Is(h.announced[0], config.ErrChanged) {
			t.Errorf("announced %v", h.announced)
		}
		h.stop(t)
	})
}

func TestConnectionMessagesCanBeChanged(t *testing.T) {
	var out bytes.Buffer
	events := make(chan source.Event, 3)
	events <- source.Event{Kind: source.KindMonitors, Monitors: []edge.Rect{monitor}}
	events <- source.Event{Kind: source.KindDisconnected}
	close(events)
	d := Deps{
		Switch:    func(context.Context, int) error { return nil },
		Logger:    slog.New(slog.NewTextHandler(&out, nil)),
		Connected: "sondeo activo", Disconnected: "salto desactivado",
	}
	if err := Run(context.Background(), Params{}, d, events); err != nil {
		t.Fatal(err)
	}
	if s := out.String(); !strings.Contains(s, "sondeo activo") || !strings.Contains(s, "salto desactivado") || strings.Contains(s, "extensión") {
		t.Errorf("log:\n%s", s)
	}
}
