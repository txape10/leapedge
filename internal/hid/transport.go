// Package hid defines the platform-independent view of one open HID++
// collection of a device. The platform-specific code (Linux hidraw, Windows
// HID API) lives in other files of this package and is added in later steps.
package hid

import "time"

// Transport is one open HID++ collection.
//
// Write sends one report; byte 0 is the report ID.
// Read waits at most timeout for one report, copies it into buf and returns
// its length n, which must satisfy 0 <= n <= len(buf). It returns 0, nil only
// when the timeout elapsed without receiving anything.
// Implementations must be safe for a Read and a Write running at the same time.
type Transport interface {
	Write(report []byte) error
	Read(buf []byte, timeout time.Duration) (int, error)
	Close() error
}
