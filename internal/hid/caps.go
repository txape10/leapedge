package hid

// Windows reports each HID collection with its usage page and the length of
// its input and output reports (HIDP_CAPS). hidpp only speaks the long report
// (0x11, 20 bytes with the report ID), so those are the collections it can use.

const hidppReportLen = 20

// isHIDPPCollection says whether a collection of a Logitech device carries
// HID++ long reports: a vendor page used by HID++ (see PageVendorFF43 and
// PageVendorFF00) and 20-byte input and output reports. Anything else (the
// 7-byte short collection of a receiver, the pointer, the keyboard) is left out.
func isHIDPPCollection(vendor, page, inLen, outLen uint16) bool {
	return vendor == VendorLogitech &&
		(page == PageVendorFF43 || page == PageVendorFF00) &&
		inLen == hidppReportLen && outLen == hidppReportLen
}
