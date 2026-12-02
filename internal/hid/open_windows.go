//go:build windows && (amd64 || arm64)

package hid

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
)

// writeTimeout bounds one write: a mouse that is on another channel may still
// be listed as present, and the write would then wait forever.
const writeTimeout = time.Second

// Open opens a HID collection by its device interface path for reading and
// writing. The handle is overlapped so reads and writes can time out.
func Open(path string) (Transport, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		if errors.Is(err, errSharingViolation) {
			return nil, fmt.Errorf("otro programa tiene el ratón en exclusiva (¿Logi Options+?): %w", err)
		}
		return nil, err
	}
	f := os.NewFile(uintptr(h), "hid")
	t, err := newFileTransport(f)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("hid: %w", err)
	}
	t.writeTimeout = writeTimeout
	return t, nil
}
