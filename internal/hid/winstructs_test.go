//go:build amd64 || arm64

package hid

import (
	"testing"
	"unsafe"
)

func TestWindowsStructLayout(t *testing.T) {
	var c hidpCaps
	if unsafe.Offsetof(c.NumberLinkCollectionNodes) != 44 || unsafe.Offsetof(c.OutputReportByteLength) != 6 {
		t.Error("unexpected HIDP_CAPS offsets")
	}
	var d spDeviceInterfaceData
	if unsafe.Offsetof(d.Flags) != 20 || unsafe.Offsetof(d.Reserved) != 24 {
		t.Error("unexpected SP_DEVICE_INTERFACE_DATA offsets")
	}
}

func TestPathFromDetail(t *testing.T) {
	// cbSize, then "AB" and a NUL, then garbage after the NUL
	buf := []uint32{8, 'A' | 'B'<<16, 0 | 'Z'<<16}
	if got := pathFromDetail(buf); got != "AB" {
		t.Errorf("got %q, want AB", got)
	}
	if got := pathFromDetail([]uint32{8, 'A' | 'B'<<16}); got != "AB" { // no NUL
		t.Errorf("no NUL: got %q, want AB", got)
	}
	if got := pathFromDetail([]uint32{8}); got != "" {
		t.Errorf("too short: got %q", got)
	}
}
