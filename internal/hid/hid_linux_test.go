//go:build linux

package hid

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// addNode creates root/<name>/device -> <devs>/<node> holding uevent and, when
// rdesc is not nil, report_descriptor.
func addNode(t *testing.T, root, name, node, uevent string, rdesc []byte) {
	t.Helper()
	real := filepath.Join(filepath.Dir(root), "devs", node)
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(root, name, "device")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(real, "uevent"), []byte(uevent), 0o644); err != nil {
		t.Fatal(err)
	}
	if rdesc != nil {
		if err := os.WriteFile(filepath.Join(real, "report_descriptor"), rdesc, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func newRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "hidraw")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func mouseUevent(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/mx_master_3s_bt.uevent")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func mouseDescriptor(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/mx_master_3s_bt.rdesc")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestEnumerateRealMouse(t *testing.T) {
	root := newRoot(t)
	addNode(t, root, "hidraw2", "0005:046D:B034.0004", mouseUevent(t), mouseDescriptor(t))

	devs, err := enumerateSysfs(root)
	if err != nil || len(devs) != 1 {
		t.Fatalf("got (%d devices, %v), want 1 device", len(devs), err)
	}
	d := devs[0]
	if d.Err != nil {
		t.Fatalf("unexpected device error: %v", d.Err)
	}
	if d.Path != "/dev/hidraw2" || d.Node != "0005:046D:B034.0004" || d.Name != "Logitech MX Master 3S" {
		t.Errorf("unexpected identity: %+v", d)
	}
	if d.Bus != 0x0005 || d.Vendor != VendorLogitech || d.Product != 0xB034 {
		t.Errorf("ids %04x:%04x:%04x, want 0005:046d:b034", d.Bus, d.Vendor, d.Product)
	}
	if !d.HIDPP {
		t.Error("HIDPP is false for the real mouse")
	}
}

func TestEnumerateSortsNumericallyAndSkipsOtherEntries(t *testing.T) {
	root := newRoot(t)
	for _, n := range []string{"hidraw10", "hidraw2", "hidraw0"} {
		addNode(t, root, n, n, "HID_ID=0003:0000046D:0000C34B\nHID_NAME=Logitech USB Keyboard\n", []byte{0x05, 0x01})
	}
	if err := os.Mkdir(filepath.Join(root, "other"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "hidrawX"), 0o755); err != nil {
		t.Fatal(err)
	}
	devs, err := enumerateSysfs(root)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range devs {
		got = append(got, d.Path)
		if d.HIDPP {
			t.Errorf("%s: keyboard reported as HID++", d.Path)
		}
	}
	if strings.Join(got, " ") != "/dev/hidraw0 /dev/hidraw2 /dev/hidraw10" {
		t.Errorf("order %v", got)
	}
}

func TestEnumerateKeepsGoingAfterABrokenNode(t *testing.T) {
	root := newRoot(t)
	addNode(t, root, "hidraw0", "a", "HID_ID=0003:0000046D:0000C34B\n", nil)                // no report_descriptor
	addNode(t, root, "hidraw1", "b", "HID_ID=0003:0000046D\n", []byte{0x05, 0x01})          // bad HID_ID
	addNode(t, root, "hidraw2", "c", "HID_ID=0003:0001046D:0000C34B\n", []byte{0x05, 0x01}) // vendor too large
	addNode(t, root, "hidraw3", "d", "HID_NAME=no id\n", []byte{0x05, 0x01})                // no HID_ID
	addNode(t, root, "hidraw4", "e", "HID_ID=0003:0000046D:0000C34B\n", []byte{0x06, 0x43}) // truncated descriptor
	addNode(t, root, "hidraw5", "f", "HID_ID=0003:0000046D:0000C34B\n", make([]byte, 4097)) // descriptor too big
	addNode(t, root, "hidraw6", "g", "HID_ID=0005:0000046D:0000B034\n", mouseDescriptor(t)) // fine
	devs, err := enumerateSysfs(root)
	if err != nil || len(devs) != 7 {
		t.Fatalf("got (%d devices, %v), want 7 devices", len(devs), err)
	}
	for i, d := range devs[:6] {
		if d.Err == nil {
			t.Errorf("hidraw%d: no error recorded", i)
		}
		if d.HIDPP {
			t.Errorf("hidraw%d: broken node reported as HID++", i)
		}
	}
	if devs[6].Err != nil || !devs[6].HIDPP {
		t.Errorf("good node after broken ones: %+v", devs[6])
	}
}

func TestEnumerateMissingAndEmptyRoot(t *testing.T) {
	if _, err := enumerateSysfs(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Error("missing root: no error")
	}
	devs, err := enumerateSysfs(newRoot(t))
	if err != nil || len(devs) != 0 {
		t.Errorf("empty root: got (%d devices, %v), want none", len(devs), err)
	}
}

func TestEnumerateWithoutSymlinkLeavesNodeEmpty(t *testing.T) {
	root := newRoot(t)
	dir := filepath.Join(root, "hidraw0", "device") // a plain directory, not a link
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "uevent"), []byte("HID_ID=0003:0000046D:0000C34B\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "report_descriptor"), []byte{0x05, 0x01}, 0o644); err != nil {
		t.Fatal(err)
	}
	devs, err := enumerateSysfs(root)
	if err != nil || len(devs) != 1 || devs[0].Err != nil || devs[0].Node != "" {
		t.Errorf("got (%+v, %v), want one good device with an empty Node", devs, err)
	}
}

func TestEnumerateIgnoresHIDPPLookalikesFromOtherVendors(t *testing.T) {
	root := newRoot(t)
	addNode(t, root, "hidraw0", "a", "HID_ID=0003:00001234:00005678\n", mouseDescriptor(t))
	addNode(t, root, "hidraw+1", "b", "HID_ID=0005:0000046D:0000B034\n", mouseDescriptor(t))
	devs, err := enumerateSysfs(root)
	if err != nil || len(devs) != 1 {
		t.Fatalf("got (%d devices, %v), want 1 (hidraw+1 is not a node)", len(devs), err)
	}
	if devs[0].HIDPP {
		t.Error("a non-Logitech device with a HID++ descriptor was marked HIDPP")
	}
}
