package hid

import "errors"

// HID++ report IDs and vendor usage pages. They are repeated here because
// package hidpp imports this package, not the other way round.
const (
	PageVendorFF00 uint16 = 0xFF00 // receivers and USB cable
	PageVendorFF43 uint16 = 0xFF43 // Bluetooth, device connected directly

	ReportShort    byte = 0x10
	ReportLong     byte = 0x11
	ReportVeryLong byte = 0x12

	VendorLogitech uint16 = 0x046D
)

var (
	// ErrDescriptorTruncated means an item announces more data than is left.
	ErrDescriptorTruncated = errors.New("hid: report descriptor is truncated")
	// ErrDescriptorMalformed means the descriptor breaks the structure rules
	// ParseDescriptor relies on.
	ErrDescriptorMalformed = errors.New("hid: report descriptor is malformed")
)

// Limits that keep a hostile or corrupt descriptor from growing without bound.
const (
	maxDepth     = 32
	maxPushDepth = 16
	maxField     = 1 << 12 // Report Size and Report Count
	maxBits      = 1 << 28 // total per report and direction
)

// Collection is a top-level collection of a descriptor.
type Collection struct {
	UsagePage, Usage uint16
}

// ReportInfo gives the size, in bits and without the report ID, of one report
// ID inside one top-level collection. ID 0 means the device does not use report
// IDs.
type ReportInfo struct {
	ID          byte
	Collection  int // index into Descriptor.Collections
	InputBits   int
	OutputBits  int
	FeatureBits int
}

// Descriptor is the part of a HID report descriptor LeapEdge looks at.
type Descriptor struct {
	Collections []Collection
	Reports     []ReportInfo
}

// HasHIDPP reports whether the device carries HID++ traffic: a short or long
// report inside a collection of a Logitech vendor page.
func (d Descriptor) HasHIDPP() bool {
	for _, r := range d.Reports {
		if r.ID != ReportShort && r.ID != ReportLong {
			continue
		}
		page := d.Collections[r.Collection].UsagePage
		if page == PageVendorFF00 || page == PageVendorFF43 {
			return true
		}
	}
	return false
}

// Item types and tags (HID 1.11, section 6.2.2).
const (
	typeMain   = 0
	typeGlobal = 1
	typeLocal  = 2

	mainInput      = 0x8
	mainOutput     = 0x9
	mainCollection = 0xA
	mainFeature    = 0xB
	mainEnd        = 0xC

	globalUsagePage  = 0x0
	globalReportSize = 0x7
	globalReportID   = 0x8
	globalReportCnt  = 0x9
	globalPush       = 0xA
	globalPop        = 0xB

	localUsage = 0x0

	longItemPrefix = 0xFE
)

type globalState struct {
	page  uint16
	size  int
	count int
	id    byte
}

// ParseDescriptor reads the top-level collections and the report sizes of a
// report descriptor. Everything else (logical and physical ranges, usage
// ranges, delimiters) is skipped.
//
// A collection left open at the end of the data is accepted: the data read so
// far is still returned. Truncated items and broken nesting are errors.
func ParseDescriptor(b []byte) (Descriptor, error) {
	var (
		d        Descriptor
		g        globalState
		stack    []globalState
		depth    int
		top      = -1
		usage    uint16 // first Usage of the current main item, local state
		usageSet bool
		usagePg  uint16 // page carried by a 4-byte Usage, 0 if none
	)
	for i := 0; i < len(b); {
		prefix := b[i]
		if prefix == longItemPrefix {
			if i+3 > len(b) {
				return d, ErrDescriptorTruncated
			}
			end := i + 3 + int(b[i+1])
			if end > len(b) {
				return d, ErrDescriptorTruncated
			}
			i = end
			continue
		}
		size := int(prefix & 3)
		if size == 3 {
			size = 4
		}
		typ, tag := (prefix>>2)&3, prefix>>4
		if i+1+size > len(b) {
			return d, ErrDescriptorTruncated
		}
		var v uint32
		for k := 0; k < size; k++ {
			v |= uint32(b[i+1+k]) << (8 * k)
		}
		i += 1 + size

		switch typ {
		case typeGlobal:
			switch tag {
			case globalUsagePage:
				g.page = uint16(v)
			case globalReportSize, globalReportCnt:
				if v > maxField {
					return d, ErrDescriptorMalformed
				}
				if tag == globalReportSize {
					g.size = int(v)
				} else {
					g.count = int(v)
				}
			case globalReportID:
				if v == 0 || v > 0xFF {
					return d, ErrDescriptorMalformed
				}
				g.id = byte(v)
			case globalPush:
				if len(stack) >= maxPushDepth {
					return d, ErrDescriptorMalformed
				}
				stack = append(stack, g)
			case globalPop:
				if len(stack) == 0 {
					return d, ErrDescriptorMalformed
				}
				g = stack[len(stack)-1]
				stack = stack[:len(stack)-1]
			}
		case typeLocal:
			if tag == localUsage && !usageSet {
				usage, usageSet = uint16(v), true
				if size == 4 {
					usagePg = uint16(v >> 16)
				}
			}
		case typeMain:
			switch tag {
			case mainCollection:
				depth++
				if depth > maxDepth {
					return d, ErrDescriptorMalformed
				}
				if depth == 1 {
					page := g.page
					if usagePg != 0 {
						page = usagePg
					}
					d.Collections = append(d.Collections, Collection{UsagePage: page, Usage: usage})
					top = len(d.Collections) - 1
				}
			case mainEnd:
				if depth == 0 {
					return d, ErrDescriptorMalformed
				}
				depth--
				if depth == 0 {
					top = -1
				}
			case mainInput, mainOutput, mainFeature:
				if top < 0 {
					return d, ErrDescriptorMalformed
				}
				if err := d.addBits(top, g, tag); err != nil {
					return d, err
				}
			}
			usage, usageSet, usagePg = 0, false, 0
		}
	}
	return d, nil
}

// addBits adds size*count bits to the report g.id of collection coll.
func (d *Descriptor) addBits(coll int, g globalState, tag byte) error {
	idx := -1
	for k := range d.Reports {
		if d.Reports[k].ID == g.id && d.Reports[k].Collection == coll {
			idx = k
			break
		}
	}
	if idx < 0 {
		d.Reports = append(d.Reports, ReportInfo{ID: g.id, Collection: coll})
		idx = len(d.Reports) - 1
	}
	r := &d.Reports[idx]
	var total *int
	switch tag {
	case mainInput:
		total = &r.InputBits
	case mainOutput:
		total = &r.OutputBits
	default:
		total = &r.FeatureBits
	}
	*total += g.size * g.count
	if *total > maxBits {
		return ErrDescriptorMalformed
	}
	return nil
}
