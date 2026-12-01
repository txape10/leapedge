// Package hidpp builds and parses the few HID++ 2.0 messages LeapEdge needs:
// looking up a feature index (ROOT.GetFeature) and switching the Easy-Switch
// channel (CHANGE_HOST.SetCurrentHost).
//
// It has no dependency on any operating system API. The message layout was
// written from the public HID++ documentation and from reading how other
// open-source projects (Solaar, CleverSwitch) interoperate; see CREDITS.md.
package hidpp

import "errors"

const (
	// ReportLong is the report ID of a long HID++ message.
	ReportLong byte = 0x11
	// LongLength is the size in bytes of a long HID++ message.
	LongLength = 20

	// DeviceDirect is the device index of a device connected straight to the
	// computer (Bluetooth or USB cable), as opposed to one behind a receiver.
	DeviceDirect byte = 0xFF

	// FeatureRoot is the HID++ 2.0 ROOT feature, always at index 0.
	FeatureRoot uint16 = 0x0000
	// FeatureChangeHost is the feature that switches the Easy-Switch channel.
	FeatureChangeHost uint16 = 0x1814

	// SoftwareIDFeature and SoftwareIDHost identify our requests. A device
	// echoes the software ID in its answer; 0 is reserved for notifications.
	SoftwareIDFeature byte = 0x0A
	SoftwareIDHost    byte = 0x0B

	functionGetFeature     byte = 0x0
	functionSetCurrentHost byte = 0x1

	rootFeatureIndex byte = 0x00
	errorMarker      byte = 0xFF
)

// MaxHost is the highest zero-based Easy-Switch channel LeapEdge will request
// (three channels, 0 to 2). Raise it if a supported device has more.
const MaxHost byte = 2

var (
	// ErrInvalidFeatureIndex is returned when a feature index cannot address a
	// real feature (0 is ROOT and 0xFF marks error reports).
	ErrInvalidFeatureIndex = errors.New("hidpp: invalid feature index")
	// ErrInvalidHost is returned when the requested channel is above MaxHost.
	ErrInvalidHost = errors.New("hidpp: invalid host (channel) index")
)

func callByte(function, softwareID byte) byte {
	return function<<4 | softwareID&0x0F
}

// BuildGetFeature returns the ROOT.GetFeature request asking at which index
// the device implements featureID.
func BuildGetFeature(device byte, featureID uint16) []byte {
	msg := make([]byte, LongLength)
	msg[0] = ReportLong
	msg[1] = device
	msg[2] = rootFeatureIndex
	msg[3] = callByte(functionGetFeature, SoftwareIDFeature)
	msg[4] = byte(featureID >> 8)
	msg[5] = byte(featureID)
	return msg
}

// BuildSetCurrentHost returns the CHANGE_HOST.SetCurrentHost request. host is
// the zero-based Easy-Switch channel (channel 1 is host 0). The device does
// not answer this request.
func BuildSetCurrentHost(device, featureIndex, host byte) ([]byte, error) {
	if featureIndex == rootFeatureIndex || featureIndex == errorMarker {
		return nil, ErrInvalidFeatureIndex
	}
	if host > MaxHost {
		return nil, ErrInvalidHost
	}
	msg := make([]byte, LongLength)
	msg[0] = ReportLong
	msg[1] = device
	msg[2] = featureIndex
	msg[3] = callByte(functionSetCurrentHost, SoftwareIDHost)
	msg[4] = host
	return msg, nil
}

// Kind tells what a received report is.
type Kind int

const (
	// KindIgnored is anything LeapEdge does not act on: other report types,
	// truncated reports and notifications (software ID 0).
	KindIgnored Kind = iota
	// KindResponse is the answer to a request of ours.
	KindResponse
	// KindError is an error report for a request of ours.
	KindError
)

// Report is a parsed long HID++ report.
type Report struct {
	Kind         Kind
	Device       byte
	FeatureIndex byte // for KindError: the feature index of the failed request
	Function     byte
	SoftwareID   byte
	ErrorCode    byte   // KindError only
	Payload      []byte // KindResponse only: the 16 bytes after the call byte
}

// Parse classifies one received report. It never panics on short or odd input.
// Reports longer than LongLength are tolerated and only the first LongLength
// bytes are used.
func Parse(raw []byte) Report {
	if len(raw) < LongLength || raw[0] != ReportLong {
		return Report{}
	}
	r := Report{Device: raw[1]}
	if raw[2] == errorMarker {
		r.Kind = KindError
		r.FeatureIndex = raw[3]
		r.Function = raw[4] >> 4
		r.SoftwareID = raw[4] & 0x0F
		r.ErrorCode = raw[5]
		return r
	}
	r.SoftwareID = raw[3] & 0x0F
	if r.SoftwareID == 0 {
		return Report{}
	}
	r.Kind = KindResponse
	r.FeatureIndex = raw[2]
	r.Function = raw[3] >> 4
	r.Payload = append([]byte(nil), raw[4:LongLength]...)
	return r
}
