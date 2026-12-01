package hidpp

import (
	"bytes"
	"errors"
	"reflect"
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

// step is one scripted result of Transport.Read. A step with nil data and no
// error is a timeout.
type step struct {
	data    []byte
	err     error
	elapsed time.Duration
	forceN  *int // makes Read return this length whatever the data is
}

type fakeTransport struct {
	clock    *fakeClock
	reads    []step
	writes   [][]byte
	timeouts []time.Duration
	writeErr error
}

func (f *fakeTransport) Write(report []byte) error {
	if f.writeErr != nil {
		return f.writeErr
	}
	f.writes = append(f.writes, append([]byte(nil), report...))
	return nil
}

func (f *fakeTransport) Read(buf []byte, timeout time.Duration) (int, error) {
	f.timeouts = append(f.timeouts, timeout)
	if len(f.reads) == 0 {
		f.clock.advance(timeout)
		return 0, nil
	}
	s := f.reads[0]
	f.reads = f.reads[1:]
	f.clock.advance(s.elapsed)
	if s.err != nil {
		return 0, s.err
	}
	if s.forceN != nil {
		return *s.forceN, nil
	}
	if s.data == nil {
		return 0, nil
	}
	return copy(buf, s.data), nil
}

func (f *fakeTransport) Close() error { return nil }

func newTestConn(reads ...step) (*Conn, *fakeTransport) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	tr := &fakeTransport{clock: clock, reads: reads}
	c := NewConn(tr, DeviceDirect)
	c.now = clock.now
	return c, tr
}

func data(t testing.TB, prefix string) step { return step{data: msg(t, prefix)} }

func TestFeatureIndexSkipsEverythingThatIsNotTheAnswer(t *testing.T) {
	c, tr := newTestConn(
		step{data: []byte{0x02, 0x00, 0x01, 0x00, 0x03, 0x00, 0x00, 0x00}}, // mouse movement
		data(t, "11ff000b09"),   // answer to another software ID
		data(t, "11ff090001"),   // notification
		data(t, "1101000a07"),   // another device
		data(t, "11ffff000b02"), // error for another software ID
		data(t, "11ff010a05"),   // our software ID but another feature index
		data(t, "11ff000a09"),   // the real answer
	)
	index, err := c.FeatureIndex(FeatureChangeHost)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if index != 0x09 {
		t.Errorf("index %#x, want 0x09", index)
	}
	if len(tr.writes) != 1 || !bytes.Equal(tr.writes[0], BuildGetFeature(DeviceDirect, FeatureChangeHost)) {
		t.Errorf("unexpected writes: %x", tr.writes)
	}
}

func TestFeatureIndexNotSupported(t *testing.T) {
	c, _ := newTestConn(data(t, "11ff000a00"))
	if _, err := c.FeatureIndex(FeatureChangeHost); !errors.Is(err, ErrFeatureNotSupported) {
		t.Errorf("error %v, want ErrFeatureNotSupported", err)
	}
}

func TestFeatureIndexDeviceError(t *testing.T) {
	c, _ := newTestConn(data(t, "11ffff000a02"))
	_, err := c.FeatureIndex(FeatureChangeHost)
	var devErr DeviceError
	if !errors.As(err, &devErr) || devErr.Code != 0x02 {
		t.Errorf("error %v, want DeviceError{0x02}", err)
	}
}

func TestFeatureIndexRetriesAfterATimeout(t *testing.T) {
	c, tr := newTestConn(
		step{elapsed: DefaultTimeout}, // first attempt: nothing arrives
		data(t, "11ff000a09"),
	)
	index, err := c.FeatureIndex(FeatureChangeHost)
	if err != nil || index != 0x09 {
		t.Fatalf("got (%#x, %v), want (0x09, nil)", index, err)
	}
	if len(tr.writes) != 2 {
		t.Errorf("%d writes, want 2", len(tr.writes))
	}
}

func TestFeatureIndexGivesUpAfterAllAttempts(t *testing.T) {
	c, tr := newTestConn()
	_, err := c.FeatureIndex(FeatureChangeHost)
	if !errors.Is(err, ErrTimeout) {
		t.Errorf("error %v, want ErrTimeout", err)
	}
	if want := 1 + DefaultRetries; len(tr.writes) != want {
		t.Errorf("%d writes, want %d", len(tr.writes), want)
	}
}

func TestFeatureIndexNoiseDoesNotExtendTheDeadline(t *testing.T) {
	noise := step{data: []byte{0x02, 0, 0, 0, 0, 0, 0, 0}, elapsed: 200 * time.Millisecond}
	c, tr := newTestConn(noise, noise, noise)
	_, err := c.FeatureIndex(FeatureChangeHost)
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("error %v, want ErrTimeout", err)
	}
	ms := time.Millisecond
	want := []time.Duration{500 * ms, 300 * ms, 100 * ms, 500 * ms, 500 * ms}
	if !reflect.DeepEqual(tr.timeouts, want) {
		t.Errorf("read timeouts %v, want %v", tr.timeouts, want)
	}
}

func TestFeatureIndexWriteErrorStopsImmediately(t *testing.T) {
	boom := errors.New("boom")
	c, tr := newTestConn()
	tr.writeErr = boom
	_, err := c.FeatureIndex(FeatureChangeHost)
	if !errors.Is(err, boom) {
		t.Errorf("error %v, want it to wrap boom", err)
	}
	if len(tr.timeouts) != 0 {
		t.Errorf("Read was called %d times after a failed write", len(tr.timeouts))
	}
}

func TestFeatureIndexReadError(t *testing.T) {
	boom := errors.New("boom")
	c, tr := newTestConn(step{err: boom})
	_, err := c.FeatureIndex(FeatureChangeHost)
	if !errors.Is(err, boom) {
		t.Errorf("error %v, want it to wrap boom", err)
	}
	if len(tr.writes) != 1 {
		t.Errorf("%d writes, want 1 (a read error is not retried)", len(tr.writes))
	}
}

func TestSetCurrentHostWritesTheExpectedReport(t *testing.T) {
	c, tr := newTestConn()
	if err := c.SetCurrentHost(0x09, 2); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(tr.writes) != 1 || !bytes.Equal(tr.writes[0], msg(t, "11ff091b02")) {
		t.Errorf("unexpected writes: %x", tr.writes)
	}
}

func TestSetCurrentHostRejectsReservedIndexWithoutWriting(t *testing.T) {
	c, tr := newTestConn()
	if err := c.SetCurrentHost(0, 1); !errors.Is(err, ErrInvalidFeatureIndex) {
		t.Errorf("error %v, want ErrInvalidFeatureIndex", err)
	}
	if len(tr.writes) != 0 {
		t.Errorf("wrote %x for an invalid request", tr.writes)
	}
}

func TestSetCurrentHostWriteError(t *testing.T) {
	boom := errors.New("boom")
	c, tr := newTestConn()
	tr.writeErr = boom
	if err := c.SetCurrentHost(0x09, 1); !errors.Is(err, boom) {
		t.Errorf("error %v, want it to wrap boom", err)
	}
}

func TestSetCurrentHostRejectsInvalidHostWithoutWriting(t *testing.T) {
	c, tr := newTestConn()
	if err := c.SetCurrentHost(0x09, MaxHost+1); !errors.Is(err, ErrInvalidHost) {
		t.Errorf("error %v, want ErrInvalidHost", err)
	}
	if len(tr.writes) != 0 {
		t.Errorf("wrote %x for an invalid request", tr.writes)
	}
}

func TestFeatureIndexRejectsAnInvalidReadLength(t *testing.T) {
	for _, n := range []int{-1, 65, 1 << 20} {
		n := n
		c, tr := newTestConn(step{forceN: &n})
		_, err := c.FeatureIndex(FeatureChangeHost)
		if !errors.Is(err, ErrBadTransport) {
			t.Errorf("n=%d: error %v, want ErrBadTransport", n, err)
		}
		if len(tr.writes) != 1 {
			t.Errorf("n=%d: %d writes, want 1 (a broken transport is not retried)", n, len(tr.writes))
		}
	}
}

func TestFeatureIndexWithoutRetries(t *testing.T) {
	c, tr := newTestConn()
	c.Retries = 0
	if _, err := c.FeatureIndex(FeatureChangeHost); !errors.Is(err, ErrTimeout) {
		t.Errorf("error %v, want ErrTimeout", err)
	}
	if len(tr.writes) != 1 {
		t.Errorf("%d writes, want 1", len(tr.writes))
	}
}

func TestFeatureIndexIgnoresErrorsForOtherCalls(t *testing.T) {
	c, _ := newTestConn(
		data(t, "11ffff010a02"), // our software ID, but the failed request was for another feature index
		data(t, "11ffff001a02"), // our software ID and index, but another function
		data(t, "11ff000a09"),   // the real answer
	)
	index, err := c.FeatureIndex(FeatureChangeHost)
	if err != nil || index != 0x09 {
		t.Errorf("got (%#x, %v), want (0x09, nil)", index, err)
	}
}

func TestZeroValueFieldsFallBackToSafeDefaults(t *testing.T) {
	tr := &fakeTransport{clock: &fakeClock{}, reads: []step{data(t, "11ff000a09")}}
	c := &Conn{T: tr, Dev: DeviceDirect} // no Timeout, no Retries, no test clock
	index, err := c.FeatureIndex(FeatureChangeHost)
	if err != nil || index != 0x09 {
		t.Fatalf("got (%#x, %v), want (0x09, nil)", index, err)
	}
	if len(tr.timeouts) != 1 || tr.timeouts[0] <= 0 || tr.timeouts[0] > DefaultTimeout {
		t.Errorf("read timeouts %v, want one positive value up to %v", tr.timeouts, DefaultTimeout)
	}
}
