package hid

import (
	"errors"
	"os"
	"reflect"
	"testing"
)

// Descriptor building blocks (prefix byte already includes the size).
var (
	hidppCollection = []byte{0x06, 0x43, 0xFF, 0x0A, 0x02, 0x02, 0xA1, 0x01} // page FF43, usage 0x0202, Application
	endCollection   = []byte{0xC0}
)

func cat(parts ...[]byte) []byte {
	var out []byte
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// report returns the items declaring Report ID id with one 8-bit input and
// one 8-bit output field, each count bytes long.
func report(id, count byte) []byte {
	return []byte{0x85, id, 0x75, 0x08, 0x95, count, 0x81, 0x00, 0x91, 0x00}
}

func TestParseDescriptorRealMouse(t *testing.T) {
	raw, err := os.ReadFile("testdata/mx_master_3s_bt.rdesc")
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) != 97 {
		t.Fatalf("fixture is %d bytes, want 97", len(raw))
	}
	d, err := ParseDescriptor(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantColl := []Collection{{0x01, 0x02}, {PageVendorFF43, 0x0202}}
	if !reflect.DeepEqual(d.Collections, wantColl) {
		t.Errorf("collections %+v, want %+v", d.Collections, wantColl)
	}
	var long *ReportInfo
	for i := range d.Reports {
		if d.Reports[i].ID == ReportLong {
			long = &d.Reports[i]
		}
	}
	if long == nil || long.Collection != 1 || long.InputBits != 19*8 || long.OutputBits != 19*8 {
		t.Errorf("long report: %+v, want 19 bytes in both directions in collection 1", long)
	}
	if !d.HasHIDPP() {
		t.Error("HasHIDPP is false for the real mouse")
	}
}

func TestParseDescriptorHasHIDPP(t *testing.T) {
	genericMouse := []byte{0x05, 0x01, 0x09, 0x02, 0xA1, 0x01, 0x85, 0x02, 0x75, 0x08, 0x95, 0x01, 0x81, 0x06, 0xC0}
	tests := []struct {
		name string
		in   []byte
		want bool
	}{
		{"FF43 with long report", cat(hidppCollection, report(0x11, 19), endCollection), true},
		{"FF43 with short report", cat(hidppCollection, report(0x10, 6), endCollection), true},
		{"FF00 receiver style", cat([]byte{0x06, 0x00, 0xFF, 0x09, 0x01, 0xA1, 0x01}, report(0x11, 19), endCollection), true},
		{"generic mouse", genericMouse, false},
		{"FF43 without HID++ report IDs", cat(hidppCollection, report(0x20, 19), endCollection), false},
		{"very long report alone is not enough", cat(hidppCollection, report(0x12, 60), endCollection), false},
		{"long report in a non-vendor collection", cat([]byte{0x05, 0x01, 0x09, 0x02, 0xA1, 0x01}, report(0x11, 19), endCollection), false},
		{"empty", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, err := ParseDescriptor(tt.in)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := d.HasHIDPP(); got != tt.want {
				t.Errorf("HasHIDPP() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestParseDescriptorSizes(t *testing.T) {
	d, err := ParseDescriptor(cat(hidppCollection, report(0x10, 6), report(0x11, 19), endCollection))
	if err != nil {
		t.Fatal(err)
	}
	want := []ReportInfo{
		{ID: 0x10, Collection: 0, InputBits: 48, OutputBits: 48},
		{ID: 0x11, Collection: 0, InputBits: 152, OutputBits: 152},
	}
	if !reflect.DeepEqual(d.Reports, want) {
		t.Errorf("reports %+v, want %+v", d.Reports, want)
	}
}

func TestParseDescriptorSeveralTopLevelCollections(t *testing.T) {
	in := cat(
		[]byte{0x05, 0x01, 0x09, 0x06, 0xA1, 0x01, 0xA1, 0x00, 0xC0, 0xC0}, // keyboard with a nested collection
		hidppCollection, report(0x11, 19), endCollection,
	)
	d, err := ParseDescriptor(in)
	if err != nil {
		t.Fatal(err)
	}
	want := []Collection{{0x01, 0x06}, {PageVendorFF43, 0x0202}}
	if !reflect.DeepEqual(d.Collections, want) {
		t.Errorf("collections %+v, want %+v", d.Collections, want)
	}
	if len(d.Reports) != 1 || d.Reports[0].Collection != 1 {
		t.Errorf("reports %+v, want one report in collection 1", d.Reports)
	}
}

func TestParseDescriptorExtendedUsage(t *testing.T) {
	// Usage (4 bytes): page 0xFF43 in the high half, usage 0x0202 in the low half.
	in := cat([]byte{0x0B, 0x02, 0x02, 0x43, 0xFF, 0xA1, 0x01}, report(0x11, 19), endCollection)
	d, err := ParseDescriptor(in)
	if err != nil {
		t.Fatal(err)
	}
	want := []Collection{{PageVendorFF43, 0x0202}}
	if !reflect.DeepEqual(d.Collections, want) {
		t.Errorf("collections %+v, want %+v", d.Collections, want)
	}
}

func TestParseDescriptorSkipsLongItems(t *testing.T) {
	in := cat(hidppCollection, []byte{0xFE, 0x03, 0x10, 0xAA, 0xBB, 0xCC}, report(0x11, 19), endCollection)
	d, err := ParseDescriptor(in)
	if err != nil || !d.HasHIDPP() {
		t.Errorf("got (%+v, %v), want HID++ and no error", d, err)
	}
}

func TestParseDescriptorPushPop(t *testing.T) {
	in := cat(hidppCollection,
		[]byte{0x85, 0x11, 0x75, 0x08, 0x95, 0x13},
		[]byte{0xA4},                   // push
		[]byte{0x75, 0x01, 0x95, 0x02}, // 1-bit, count 2
		[]byte{0xB4},                   // pop: back to 8 bits x 19
		[]byte{0x81, 0x00},
		endCollection,
	)
	d, err := ParseDescriptor(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Reports) != 1 || d.Reports[0].InputBits != 152 {
		t.Errorf("reports %+v, want 152 input bits", d.Reports)
	}
}

func TestParseDescriptorUnclosedCollectionIsTolerated(t *testing.T) {
	d, err := ParseDescriptor(cat(hidppCollection, report(0x11, 19)))
	if err != nil || !d.HasHIDPP() {
		t.Errorf("got (%+v, %v), want HID++ and no error", d, err)
	}
}

func TestParseDescriptorErrors(t *testing.T) {
	tests := []struct {
		name string
		in   []byte
		want error
	}{
		{"item without its data", []byte{0x06, 0x43}, ErrDescriptorTruncated},
		{"4-byte item cut short", []byte{0x0B, 0x01, 0x02}, ErrDescriptorTruncated},
		{"long item without length", []byte{0xFE}, ErrDescriptorTruncated},
		{"long item cut short", []byte{0xFE, 0x05, 0x10, 0x00}, ErrDescriptorTruncated},
		{"end collection without start", []byte{0xC0}, ErrDescriptorMalformed},
		{"pop without push", []byte{0xB4}, ErrDescriptorMalformed},
		{"report ID 0", cat(hidppCollection, []byte{0x85, 0x00}), ErrDescriptorMalformed},
		{"input outside a collection", []byte{0x75, 0x08, 0x95, 0x01, 0x81, 0x00}, ErrDescriptorMalformed},
		{"huge report count", cat(hidppCollection, []byte{0x96, 0xFF, 0xFF}), ErrDescriptorMalformed},
		{"too many pushes", func() []byte {
			var b []byte
			for i := 0; i <= maxPushDepth; i++ {
				b = append(b, 0xA4)
			}
			return b
		}(), ErrDescriptorMalformed},
		{"collections nested too deep", func() []byte {
			var b []byte
			for i := 0; i <= maxDepth; i++ {
				b = append(b, 0xA1, 0x01)
			}
			return b
		}(), ErrDescriptorMalformed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := ParseDescriptor(tt.in); !errors.Is(err, tt.want) {
				t.Errorf("error %v, want %v", err, tt.want)
			}
		})
	}
}

func TestParseDescriptorTotalBitsAreBounded(t *testing.T) {
	in := cat(hidppCollection, []byte{0x85, 0x11, 0x76, 0x00, 0x10, 0x96, 0x00, 0x10}) // 4096 x 4096 bits per item
	for i := 0; i < 32; i++ {
		in = append(in, 0x81, 0x00)
	}
	if _, err := ParseDescriptor(in); !errors.Is(err, ErrDescriptorMalformed) {
		t.Errorf("error %v, want ErrDescriptorMalformed", err)
	}
}

func FuzzParseDescriptor(f *testing.F) {
	real, _ := os.ReadFile("testdata/mx_master_3s_bt.rdesc")
	f.Add(real)
	f.Add(cat(hidppCollection, report(0x11, 19), endCollection))
	f.Add([]byte{0xFE, 0xFF})
	f.Fuzz(func(t *testing.T, in []byte) {
		d, _ := ParseDescriptor(in)
		d.HasHIDPP() // must not panic whatever came back
	})
}
