//go:build linux

package hid

import (
	"errors"
	"fmt"
	"os"
	"time"
)

// Open opens a hidraw node (like /dev/hidraw2) for reading and writing.
func Open(path string) (Transport, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if info.Mode()&os.ModeCharDevice == 0 {
		f.Close()
		return nil, fmt.Errorf("hidraw: %s is not a character device", path)
	}
	t, err := newFileTransport(f)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("hidraw: %s: %w", path, err)
	}
	return t, nil
}

// fileTransport is a Transport over a pollable file that delivers one HID
// report per Read, as hidraw does.
type fileTransport struct {
	f *os.File
}

// newFileTransport fails if f does not support read deadlines, because Read
// could then block forever.
func newFileTransport(f *os.File) (*fileTransport, error) {
	if err := f.SetReadDeadline(time.Time{}); err != nil {
		return nil, err
	}
	return &fileTransport{f: f}, nil
}

func (t *fileTransport) Write(report []byte) error {
	if len(report) == 0 {
		return errors.New("hidraw: empty report")
	}
	n, err := t.f.Write(report)
	if err != nil {
		return err
	}
	if n != len(report) {
		return fmt.Errorf("hidraw: short write (%d of %d bytes)", n, len(report))
	}
	return nil
}

// Read waits at most timeout for one report. buf must be larger than the
// biggest report the device sends: hidraw cuts a longer report silently. A
// timeout of zero or less counts as already elapsed.
func (t *fileTransport) Read(buf []byte, timeout time.Duration) (int, error) {
	if len(buf) == 0 {
		return 0, errors.New("hidraw: empty read buffer")
	}
	if timeout <= 0 {
		return 0, nil
	}
	if err := t.f.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return 0, err
	}
	n, err := t.f.Read(buf)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return 0, nil
	}
	if errors.Is(err, os.ErrClosed) {
		return 0, fmt.Errorf("hidraw: transport closed: %w", err)
	}
	if err != nil {
		return 0, fmt.Errorf("hidraw: read failed (device gone?): %w", err)
	}
	return n, nil
}

func (t *fileTransport) Close() error { return t.f.Close() }
