//go:build linux || (windows && (amd64 || arm64))

package switcher

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/txape10/leapedge/internal/hid"
	"github.com/txape10/leapedge/internal/hidpp"
)

// fakeMouse answers ROOT.GetFeature with index 0x0A and records the writes.
type fakeMouse struct {
	mu        sync.Mutex
	writes    [][]byte
	reply     []byte
	failHost  bool          // the SetCurrentHost write fails
	noFeature bool          // answers "feature not supported" (index 0)
	block     chan struct{} // when set, Read blocks until Close
	reading   chan struct{} // closed when Read is first entered
	readErr   error         // Read fails with this error
	devError  bool          // answers the GetFeature with an error report
	closes    int
	closed    chan struct{}
}

func newMouse() *fakeMouse {
	return &fakeMouse{closed: make(chan struct{}), reading: make(chan struct{})}
}

func (m *fakeMouse) Write(r []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writes = append(m.writes, append([]byte(nil), r...))
	if r[2] == 0x00 {
		if m.devError {
			m.reply = append([]byte{hidpp.ReportLong, hidpp.DeviceDirect, 0xFF, 0x00, hidpp.SoftwareIDFeature, 0x02}, make([]byte, 14)...)
			return nil
		}
		idx := byte(0x0A)
		if m.noFeature {
			idx = 0
		}
		m.reply = append([]byte{hidpp.ReportLong, hidpp.DeviceDirect, 0x00, hidpp.SoftwareIDFeature, idx}, make([]byte, 15)...)
		return nil
	}
	if m.failHost {
		return errors.New("write failed")
	}
	return nil
}

func (m *fakeMouse) Read(buf []byte, _ time.Duration) (int, error) {
	m.mu.Lock()
	select {
	case <-m.reading:
	default:
		close(m.reading)
	}
	readErr := m.readErr
	m.mu.Unlock()
	if readErr != nil {
		return 0, readErr
	}
	if m.block != nil {
		<-m.closed
		return 0, errors.New("closed")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.reply == nil {
		return 0, nil
	}
	n := copy(buf, m.reply)
	m.reply = nil
	return n, nil
}

func (m *fakeMouse) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closes++
	if m.closes == 1 {
		close(m.closed)
	}
	return nil
}

func (m *fakeMouse) hostWrites() [][]byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out [][]byte
	for _, w := range m.writes {
		if w[2] != 0x00 {
			out = append(out, w)
		}
	}
	return out
}

// rig wires a Switcher to fake devices: each Open returns the next mouse.
type rig struct {
	mu      sync.Mutex
	mice    []*fakeMouse
	enums   int
	opens   []string
	openErr error
	devs    []hid.DeviceInfo
	gate    chan struct{} // when set, Open waits for it to be closed
}

func newRig(mice ...*fakeMouse) *rig {
	return &rig{mice: mice, devs: []hid.DeviceInfo{{Path: "/dev/hidraw2", Name: "mouse", HIDPP: true}}}
}

func (r *rig) switcher() *Switcher {
	return New(Deps{
		Enumerate: func() ([]hid.DeviceInfo, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.enums++
			return r.devs, nil
		},
		Open: func(path string) (hid.Transport, error) {
			if r.gate != nil {
				<-r.gate
			}
			r.mu.Lock()
			defer r.mu.Unlock()
			r.opens = append(r.opens, path)
			if r.openErr != nil {
				return nil, r.openErr
			}
			if len(r.mice) == 0 {
				return nil, errors.New("no more mice")
			}
			m := r.mice[0]
			r.mice = r.mice[1:]
			return m, nil
		},
		Timeout:   2 * time.Second,
		RetryWait: time.Millisecond,
	})
}

func want(host byte) []byte {
	b := make([]byte, hidpp.LongLength)
	copy(b, []byte{0x11, 0xFF, 0x0A, 0x1B, host})
	return b
}

func TestFirstSwitchOpensAsksAndWritesTheExactBytes(t *testing.T) {
	m := newMouse()
	r := newRig(m)
	if err := r.switcher().Switch(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if len(r.opens) != 1 || m.closes != 1 {
		t.Errorf("opens %v, closes %d, want one open and one close", r.opens, m.closes)
	}
	if len(m.writes) != 2 || !bytes.Equal(m.writes[0], hidpp.BuildGetFeature(hidpp.DeviceDirect, hidpp.FeatureChangeHost)) ||
		!bytes.Equal(m.writes[1], want(0)) {
		t.Errorf("writes %x", m.writes)
	}
}

func TestEveryChannelMapsToItsHost(t *testing.T) {
	for channel, host := range map[int]byte{1: 0, 2: 1, 3: 2} {
		m := newMouse()
		if err := newRig(m).switcher().Switch(context.Background(), channel); err != nil {
			t.Fatal(err)
		}
		if w := m.hostWrites(); len(w) != 1 || !bytes.Equal(w[0], want(host)) {
			t.Errorf("channel %d: %x, want host %d", channel, w, host)
		}
	}
}

func TestSecondSwitchListsAgainAndFollowsTheNewNode(t *testing.T) {
	m1, m2 := newMouse(), newMouse()
	r := newRig(m1, m2)
	s := r.switcher()
	if err := s.Switch(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	r.devs = []hid.DeviceInfo{{Path: "/dev/hidraw3", Name: "mouse", HIDPP: true}}
	r.mu.Unlock()
	if err := s.Switch(context.Background(), 2); err != nil {
		t.Fatal(err)
	}
	if r.enums != 2 || len(r.opens) != 2 || r.opens[1] != "/dev/hidraw3" {
		t.Errorf("enums %d, opens %v", r.enums, r.opens)
	}
}

func TestFailedWriteRetriesOnceAndSucceeds(t *testing.T) {
	bad, good := newMouse(), newMouse()
	bad.failHost = true
	r := newRig(bad, good)
	if err := r.switcher().Switch(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if len(r.opens) != 2 || r.enums != 2 || bad.closes != 1 || good.closes != 1 {
		t.Errorf("opens %v, enums %d, closes %d/%d", r.opens, r.enums, bad.closes, good.closes)
	}
	if w := good.hostWrites(); len(w) != 1 || !bytes.Equal(w[0], want(0)) {
		t.Errorf("retry wrote %x", w)
	}
}

func TestTwoFailedWritesGiveUp(t *testing.T) {
	a, b, c := newMouse(), newMouse(), newMouse()
	a.failHost, b.failHost = true, true
	r := newRig(a, b, c)
	err := r.switcher().Switch(context.Background(), 1)
	if err == nil || len(r.opens) != 2 || len(c.writes) != 0 {
		t.Errorf("err %v, opens %v, third mouse touched: %v", err, r.opens, len(c.writes) != 0)
	}
}

func TestErrorsThatAreNotRetried(t *testing.T) {
	t.Run("permission", func(t *testing.T) {
		r := newRig()
		r.openErr = os.ErrPermission
		err := r.switcher().Switch(context.Background(), 1)
		if !errors.Is(err, os.ErrPermission) || len(r.opens) != 1 {
			t.Errorf("err %v, opens %d", err, len(r.opens))
		}
	})
	t.Run("feature not supported", func(t *testing.T) {
		m := newMouse()
		m.noFeature = true
		r := newRig(m, newMouse())
		err := r.switcher().Switch(context.Background(), 1)
		if !errors.Is(err, hidpp.ErrFeatureNotSupported) || len(r.opens) != 1 || len(m.hostWrites()) != 0 {
			t.Errorf("err %v, opens %d, host writes %d", err, len(r.opens), len(m.hostWrites()))
		}
	})
	t.Run("no device", func(t *testing.T) {
		r := newRig()
		r.devs = nil
		if err := r.switcher().Switch(context.Background(), 1); err == nil || len(r.opens) != 0 {
			t.Errorf("err %v, opens %d", err, len(r.opens))
		}
	})
	t.Run("two devices", func(t *testing.T) {
		r := newRig()
		r.devs = append(r.devs, hid.DeviceInfo{Path: "/dev/hidraw5", HIDPP: true})
		if err := r.switcher().Switch(context.Background(), 1); err == nil || len(r.opens) != 0 {
			t.Errorf("err %v, opens %d", err, len(r.opens))
		}
	})
}

func TestInvalidChannelTouchesNothing(t *testing.T) {
	r := newRig(newMouse())
	for _, ch := range []int{-1, 0, 4, 256} {
		if err := r.switcher().Switch(context.Background(), ch); !errors.Is(err, ErrInvalidChannel) {
			t.Errorf("channel %d: %v", ch, err)
		}
	}
	if r.enums != 0 || len(r.opens) != 0 {
		t.Errorf("listed %d times, opened %d", r.enums, len(r.opens))
	}
}

func TestTimeoutClosesTheDeviceAndFreesTheSwitcher(t *testing.T) {
	stuck := newMouse()
	stuck.block = make(chan struct{})
	good := newMouse()
	r := newRig(stuck, good)
	s := r.switcher()
	s.d.Timeout = 50 * time.Millisecond

	if err := s.Switch(context.Background(), 1); !errors.Is(err, ErrTimeout) {
		t.Fatalf("err %v, want ErrTimeout", err)
	}
	stuck.mu.Lock()
	closed := stuck.closes
	stuck.mu.Unlock()
	if closed != 1 {
		t.Errorf("the stuck device was closed %d times, want once", closed)
	}
	s.d.Timeout = 2 * time.Second
	deadline := time.Now().Add(2 * time.Second)
	for {
		err := s.Switch(context.Background(), 1)
		if err == nil {
			break
		}
		if !errors.Is(err, ErrBusy) || time.Now().After(deadline) {
			t.Fatalf("switcher not usable after a timeout: %v", err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitIdle(t *testing.T, s *Switcher) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for s.busy.Load() {
		if time.Now().After(deadline) {
			t.Fatal("the switcher never became idle")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestConcurrentOrderIsDropped(t *testing.T) {
	stuck := newMouse()
	stuck.block = make(chan struct{})
	r := newRig(stuck, newMouse())
	s := r.switcher()
	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() { first <- s.Switch(ctx, 1) }()

	select {
	case <-stuck.reading: // the first order is now waiting for the mouse
	case <-time.After(2 * time.Second):
		t.Fatal("first order never reached the mouse")
	}
	if err := s.Switch(context.Background(), 2); !errors.Is(err, ErrBusy) {
		t.Errorf("second order: %v, want ErrBusy", err)
	}
	cancel()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Errorf("first order: %v, want context.Canceled", err)
	}
	waitIdle(t, s)
	stuck.mu.Lock()
	defer stuck.mu.Unlock()
	if stuck.closes != 1 {
		t.Errorf("stuck device closed %d times, want once", stuck.closes)
	}
	for _, w := range stuck.writes {
		if w[2] != 0x00 {
			t.Errorf("a host order was written: %x", w)
		}
	}
}

func TestCancelledContextStopsTheRetry(t *testing.T) {
	bad := newMouse()
	bad.failHost = true
	r := newRig(bad, newMouse())
	s := r.switcher()
	s.d.RetryWait = time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-bad.closed // the first attempt ended: the retry wait has begun
		cancel()
	}()
	if err := s.Switch(ctx, 1); err == nil {
		t.Error("no error")
	}
	waitIdle(t, s)
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.opens) != 1 {
		t.Errorf("%d opens, want 1 (the retry must not start)", len(r.opens))
	}
}

func TestAlreadyCancelledContextDoesNothing(t *testing.T) {
	r := newRig(newMouse())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := r.switcher().Switch(ctx, 1); !errors.Is(err, context.Canceled) {
		t.Errorf("err %v, want context.Canceled", err)
	}
	if r.enums != 0 || len(r.opens) != 0 {
		t.Errorf("listed %d times, opened %d", r.enums, len(r.opens))
	}
}

func TestTransportErrorWhileAskingTheIndexIsRetried(t *testing.T) {
	broken, good := newMouse(), newMouse()
	broken.readErr = errors.New("device gone")
	r := newRig(broken, good)
	if err := r.switcher().Switch(context.Background(), 3); err != nil {
		t.Fatal(err)
	}
	if len(r.opens) != 2 || len(good.hostWrites()) != 1 || len(broken.hostWrites()) != 0 {
		t.Errorf("opens %v, host writes %d/%d", r.opens, len(broken.hostWrites()), len(good.hostWrites()))
	}
}

func TestDeviceErrorAnswerIsNotRetried(t *testing.T) {
	m := newMouse()
	m.devError = true
	r := newRig(m, newMouse())
	err := r.switcher().Switch(context.Background(), 1)
	var devErr hidpp.DeviceError
	if !errors.As(err, &devErr) || len(r.opens) != 1 || len(m.hostWrites()) != 0 {
		t.Errorf("err %v, opens %d, host writes %d", err, len(r.opens), len(m.hostWrites()))
	}
}

func TestOtherOpenErrorsAreNotRetried(t *testing.T) {
	r := newRig()
	r.openErr = errors.New("busy device")
	if err := r.switcher().Switch(context.Background(), 1); err == nil || len(r.opens) != 1 {
		t.Errorf("err %v, opens %d", err, len(r.opens))
	}
}

func TestDeviceOpenedAfterTheTimeoutIsClosedAndNeverUsed(t *testing.T) {
	late := newMouse()
	r := newRig(late)
	r.gate = make(chan struct{})
	s := r.switcher()
	s.d.Timeout = 30 * time.Millisecond
	if err := s.Switch(context.Background(), 1); !errors.Is(err, ErrTimeout) {
		t.Fatalf("err %v, want ErrTimeout", err)
	}
	close(r.gate) // Open now returns, too late
	waitIdle(t, s)
	late.mu.Lock()
	defer late.mu.Unlock()
	if late.closes != 1 || len(late.writes) != 0 {
		t.Errorf("late device: %d closes, %d writes, want 1 and 0", late.closes, len(late.writes))
	}
}

func TestIsTransportError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"plain error", errors.New("read failed"), true},
		{"hidpp timeout", hidpp.ErrTimeout, false},
		{"wrapped timeout", fmt.Errorf("x: %w", hidpp.ErrTimeout), false},
		{"feature not supported", hidpp.ErrFeatureNotSupported, false},
		{"bad transport", hidpp.ErrBadTransport, false},
		{"device error", hidpp.DeviceError{Code: 2}, false},
	}
	for _, tt := range tests {
		if got := isTransportError(tt.err); got != tt.want {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
}
