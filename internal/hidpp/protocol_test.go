package hidpp

import (
	"bytes"
	"encoding/hex"
	"errors"
	"reflect"
	"testing"
)

// msg decodes prefix (hex) and pads it with zeros to a long report.
func msg(t testing.TB, prefix string) []byte {
	t.Helper()
	b, err := hex.DecodeString(prefix)
	if err != nil {
		t.Fatalf("bad hex %q: %v", prefix, err)
	}
	out := make([]byte, LongLength)
	copy(out, b)
	return out
}

func TestBuildGetFeature(t *testing.T) {
	tests := []struct {
		name    string
		device  byte
		feature uint16
		want    string
	}{
		{"change host, direct device", DeviceDirect, FeatureChangeHost, "11ff000a1814"},
		{"other feature, device 1", 0x01, 0x1B04, "1101000a1b04"},
		{"root itself", DeviceDirect, FeatureRoot, "11ff000a0000"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BuildGetFeature(tt.device, tt.feature)
			if want := msg(t, tt.want); !bytes.Equal(got, want) {
				t.Errorf("got %x, want %x", got, want)
			}
			if len(got) != LongLength {
				t.Errorf("length %d, want %d", len(got), LongLength)
			}
		})
	}
}

func TestBuildSetCurrentHost(t *testing.T) {
	tests := []struct {
		name   string
		device byte
		index  byte
		host   byte
		want   string
	}{
		{"host 0", DeviceDirect, 0x09, 0, "11ff091b00"},
		{"host 2", DeviceDirect, 0x09, 2, "11ff091b02"},
		{"other index and device", 0x02, 0x0E, 1, "11020e1b01"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := BuildSetCurrentHost(tt.device, tt.index, tt.host)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if want := msg(t, tt.want); !bytes.Equal(got, want) {
				t.Errorf("got %x, want %x", got, want)
			}
		})
	}
}

func TestBuildSetCurrentHostRejectsReservedIndexes(t *testing.T) {
	for _, index := range []byte{0x00, 0xFF} {
		got, err := BuildSetCurrentHost(DeviceDirect, index, 1)
		if !errors.Is(err, ErrInvalidFeatureIndex) {
			t.Errorf("index %#x: error %v, want ErrInvalidFeatureIndex", index, err)
		}
		if got != nil {
			t.Errorf("index %#x: got a message %x, want none", index, got)
		}
	}
}

func TestBuildSetCurrentHostRejectsHostsAboveTheMaximum(t *testing.T) {
	if _, err := BuildSetCurrentHost(DeviceDirect, 0x09, MaxHost); err != nil {
		t.Errorf("host %d rejected: %v", MaxHost, err)
	}
	for _, host := range []byte{MaxHost + 1, 0x0F, 0xFF} {
		got, err := BuildSetCurrentHost(DeviceDirect, 0x09, host)
		if !errors.Is(err, ErrInvalidHost) || got != nil {
			t.Errorf("host %d: got (%x, %v), want ErrInvalidHost and no message", host, got, err)
		}
	}
}

func TestParse(t *testing.T) {
	tests := []struct {
		name string
		in   []byte
		want Report
	}{
		{
			name: "answer to GetFeature",
			in:   msg(t, "11ff000a09"),
			want: Report{Kind: KindResponse, Device: 0xFF, FeatureIndex: 0, Function: 0, SoftwareID: 0x0A},
		},
		{
			name: "answer from another function",
			in:   msg(t, "11ff091b01"),
			want: Report{Kind: KindResponse, Device: 0xFF, FeatureIndex: 9, Function: 1, SoftwareID: 0x0B},
		},
		{
			name: "error report",
			in:   msg(t, "11ffff000a02"),
			want: Report{Kind: KindError, Device: 0xFF, FeatureIndex: 0, Function: 0, SoftwareID: 0x0A, ErrorCode: 0x02},
		},
		{
			name: "error report with software id 0 is still an error (callers must filter)",
			in:   msg(t, "11ffff000002"),
			want: Report{Kind: KindError, Device: 0xFF, ErrorCode: 0x02},
		},
		{name: "notification (software id 0)", in: msg(t, "11ff090001"), want: Report{}},
		{name: "short report id at long length", in: append([]byte{0x10}, make([]byte, LongLength-1)...), want: Report{}},
		{name: "short report id", in: []byte{0x10, 0xFF, 0x00, 0x0A, 0x09, 0x00, 0x00}, want: Report{}},
		{name: "mouse movement report", in: []byte{0x02, 0x00, 0x01, 0x00, 0x03, 0x00, 0x00, 0x00}, want: Report{}},
		{name: "truncated long report", in: msg(t, "11ff000a09")[:LongLength-1], want: Report{}},
		{name: "empty", in: nil, want: Report{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Parse(tt.in)
			payload := got.Payload
			got.Payload = nil
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
			if got.Kind == KindResponse && len(payload) != LongLength-4 {
				t.Errorf("payload length %d, want %d", len(payload), LongLength-4)
			}
		})
	}
}

func TestParseResponsePayload(t *testing.T) {
	got := Parse(msg(t, "11ff000a0900aabb"))
	if got.Kind != KindResponse {
		t.Fatalf("kind %v, want KindResponse", got.Kind)
	}
	if got.Payload[0] != 0x09 || got.Payload[2] != 0xAA || got.Payload[3] != 0xBB {
		t.Errorf("unexpected payload %x", got.Payload)
	}
}

func TestParseToleratesLongerReports(t *testing.T) {
	longer := append(msg(t, "11ff000a09"), 0xEE, 0xEE, 0xEE)
	got := Parse(longer)
	if got.Kind != KindResponse || got.Payload[0] != 0x09 || len(got.Payload) != LongLength-4 {
		t.Errorf("got %+v", got)
	}
}

func TestParseDoesNotAliasInput(t *testing.T) {
	in := msg(t, "11ff000a09")
	got := Parse(in)
	in[4] = 0x77
	if got.Payload[0] != 0x09 {
		t.Errorf("payload changed with the input buffer: %x", got.Payload)
	}
}
