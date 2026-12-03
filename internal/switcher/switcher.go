//go:build linux || (windows && (amd64 || arm64))

// Package switcher sends the "go to channel N" order to the Logitech device.
//
// Every order lists the devices again, picks the Logitech one, opens it, asks
// for the CHANGE_HOST feature index, writes the order and closes. Nothing is
// kept between orders: the device node disappears when the mouse leaves this
// computer, and a kept index could be applied to a different device.
package switcher

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/txape10/leapedge/internal/hid"
	"github.com/txape10/leapedge/internal/hidpp"
)

var (
	// ErrBusy means another order is still running; the new one is dropped.
	ErrBusy = errors.New("switcher: another order is in progress")
	// ErrInvalidChannel means the channel is not 1 to 3.
	ErrInvalidChannel = errors.New("switcher: channel must be 1, 2 or 3")
	// ErrTimeout means the order did not finish within Deps.Timeout.
	ErrTimeout = errors.New("switcher: the order timed out")
)

// Deps are the outside world. Zero fields take the real implementation.
type Deps struct {
	Enumerate func() ([]hid.DeviceInfo, error)
	Open      func(path string) (hid.Transport, error)
	Pick      func([]hid.DeviceInfo) (hid.DeviceInfo, error)
	Timeout   time.Duration // whole order; default 2 s
	RetryWait time.Duration // before the single retry; default 200 ms
}

// Switcher runs one order at a time.
type Switcher struct {
	d    Deps
	busy atomic.Bool
}

// New returns a Switcher, filling in the defaults.
func New(d Deps) *Switcher {
	if d.Enumerate == nil {
		d.Enumerate = hid.Enumerate
	}
	if d.Open == nil {
		d.Open = hid.Open
	}
	if d.Pick == nil {
		d.Pick = func(devs []hid.DeviceInfo) (hid.DeviceInfo, error) { return PickDevice(devs, "") }
	}
	if d.Timeout <= 0 {
		d.Timeout = 2 * time.Second
	}
	if d.RetryWait <= 0 {
		d.RetryWait = 200 * time.Millisecond
	}
	return &Switcher{d: d}
}

// Switch sends the device to channel 1, 2 or 3 and returns when the order was
// written, failed, timed out or ctx ended. It is safe to call from several
// goroutines; while an order runs, others get ErrBusy. A successful return
// means "written", not "the mouse arrived": the device does not answer. The
// order is never sent once ctx has ended, but ErrTimeout or a context error
// returned at the very end of an order may still follow a write that went
// through: do not resend blindly.
//
// A failed write is retried once because an error from hidraw means the report
// was not delivered; this is expected, not verified on every kernel.
func (s *Switcher) Switch(ctx context.Context, channel int) error {
	if channel < 1 || channel > int(hidpp.MaxHost)+1 {
		return ErrInvalidChannel
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.busy.CompareAndSwap(false, true) {
		return ErrBusy
	}
	ctx, cancel := context.WithTimeout(ctx, s.d.Timeout)
	defer cancel()

	open := &openTransport{}
	done := make(chan error, 1)
	go func() {
		// busy is released only when the work has really ended, so two orders
		// never overlap even after a timeout.
		defer s.busy.Store(false)
		done <- s.run(ctx, open, byte(channel-1))
	}()

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		open.abort() // unblocks a Read in progress
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return ErrTimeout
		}
		return ctx.Err()
	}
}

func (s *Switcher) run(ctx context.Context, open *openTransport, host byte) error {
	retry, err := s.attempt(ctx, open, host)
	if err == nil || !retry || ctx.Err() != nil {
		return err
	}
	select {
	case <-time.After(s.d.RetryWait):
	case <-ctx.Done():
		return err
	}
	_, err = s.attempt(ctx, open, host)
	return err
}

// attempt does one full round. retry says whether trying again could help.
func (s *Switcher) attempt(ctx context.Context, open *openTransport, host byte) (retry bool, err error) {
	devs, err := s.d.Enumerate()
	if err != nil {
		return false, fmt.Errorf("no se pudo listar los dispositivos: %w", err)
	}
	dev, err := s.d.Pick(devs)
	if err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	t, err := s.d.Open(dev.Path)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return false, fmt.Errorf("sin permiso para abrir %s (%s): %w", deviceLabel(dev), permissionHint, err)
		}
		return false, fmt.Errorf("no se pudo abrir %s: %w", deviceLabel(dev), err)
	}
	if !open.set(t) {
		return false, context.Canceled
	}
	defer open.release()

	conn := hidpp.NewConn(t, hidpp.DeviceDirect)
	index, err := conn.FeatureIndex(hidpp.FeatureChangeHost)
	if err != nil {
		return isTransportError(err), fmt.Errorf("índice del cambio de canal en %s: %w", deviceLabel(dev), err)
	}
	if err := ctx.Err(); err != nil { // never send once the order has ended
		return false, err
	}
	if err := conn.SetCurrentHost(index, host); err != nil {
		return true, fmt.Errorf("no se pudo enviar la orden a %s: %w", deviceLabel(dev), err)
	}
	return false, nil
}

// isTransportError tells a broken device node from an answer that retrying
// would not change.
func isTransportError(err error) bool {
	var devErr hidpp.DeviceError
	switch {
	case errors.Is(err, hidpp.ErrTimeout), errors.Is(err, hidpp.ErrFeatureNotSupported),
		errors.Is(err, hidpp.ErrBadTransport), errors.As(err, &devErr):
		return false
	}
	return true
}

// openTransport holds the transport of the order in progress so that the
// timeout can close it from another goroutine.
type openTransport struct {
	mu     sync.Mutex
	t      hid.Transport
	closed bool
}

// set stores t, or closes it and reports false if the order already ended.
func (o *openTransport) set(t hid.Transport) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed {
		t.Close()
		return false
	}
	o.t = t
	return true
}

// release closes the stored transport, if any; a later set still works.
func (o *openTransport) release() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.t != nil {
		o.t.Close()
		o.t = nil
	}
}

// abort ends the order for good: it closes the stored transport and makes any
// later set refuse (and close) its transport.
func (o *openTransport) abort() {
	o.mu.Lock()
	o.closed = true
	o.mu.Unlock()
	o.release()
}
