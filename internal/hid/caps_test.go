package hid

import "testing"

func TestIsHIDPPCollection(t *testing.T) {
	tests := []struct {
		name                    string
		vendor, page, inL, outL uint16
		want                    bool
	}{
		{"bluetooth long", 0x046D, 0xFF43, 20, 20, true},
		{"receiver long", 0x046D, 0xFF00, 20, 20, true},
		{"receiver short", 0x046D, 0xFF00, 7, 7, false},
		{"pointer", 0x046D, 0x0001, 8, 0, false},
		{"other vendor", 0x1234, 0xFF43, 20, 20, false},
		{"input only 20", 0x046D, 0xFF43, 20, 7, false},
		{"output only 20", 0x046D, 0xFF43, 7, 20, false},
	}
	for _, tc := range tests {
		if got := isHIDPPCollection(tc.vendor, tc.page, tc.inL, tc.outL); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
