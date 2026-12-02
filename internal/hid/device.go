package hid

// DeviceInfo describes one HID collection of a device, as listed by Enumerate.
type DeviceInfo struct {
	Path    string // /dev/hidrawN on Linux, the device interface path on Windows; not opened by Enumerate's caller
	Node    string // Linux: name of the HID device in sysfs, like 0005:046D:B034.0004
	Name    string
	Bus     uint16 // Linux only; 0 on Windows
	Vendor  uint16
	Product uint16
	HIDPP   bool       // Logitech vendor, complete description, and a HID++ report in it
	Desc    Descriptor // Linux only
	// Windows only: usage page and report lengths from HIDP_CAPS (0 on Linux).
	UsagePage uint16
	InputLen  uint16
	OutputLen uint16
	Err       error // set when this node could not be read or parsed completely
}
