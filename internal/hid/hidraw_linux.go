//go:build linux

package hid

import (
	"fmt"
	"os"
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
