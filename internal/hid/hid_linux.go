//go:build linux

package hid

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// maxDescriptorSize is the largest report descriptor read from sysfs.
const maxDescriptorSize = 4096

const sysfsHidraw = "/sys/class/hidraw"

// DeviceInfo describes one hidraw node as seen in sysfs.
type DeviceInfo struct {
	Path    string // /dev/hidrawN, not opened by this package
	Node    string // name of the HID device in sysfs, like 0005:046D:B034.0004
	Name    string
	Bus     uint16
	Vendor  uint16
	Product uint16
	HIDPP   bool // Logitech vendor, complete descriptor, and a HID++ report in it
	Desc    Descriptor
	Err     error // set when this node could not be read or parsed completely
}

// Enumerate lists every hidraw node. It only reads sysfs: it needs no
// privileges and it does not open the device nodes. A node that cannot be read
// is returned with Err set instead of failing the whole listing.
func Enumerate() ([]DeviceInfo, error) {
	return enumerateSysfs(sysfsHidraw)
}

func enumerateSysfs(root string) ([]DeviceInfo, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	type node struct {
		name string
		n    int
	}
	var nodes []node
	for _, e := range entries {
		num, ok := strings.CutPrefix(e.Name(), "hidraw")
		if !ok {
			continue
		}
		n, err := strconv.Atoi(num)
		if err != nil || strconv.Itoa(n) != num {
			continue
		}
		nodes = append(nodes, node{e.Name(), n})
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].n < nodes[j].n })

	devices := make([]DeviceInfo, 0, len(nodes))
	for _, nd := range nodes {
		devices = append(devices, readNode(root, nd.name))
	}
	return devices, nil
}

func readNode(root, name string) DeviceInfo {
	dir := filepath.Join(root, name, "device")
	info := DeviceInfo{Path: "/dev/" + name}
	if target, err := os.Readlink(dir); err == nil {
		info.Node = filepath.Base(target)
	}

	uevent, err := readLimited(filepath.Join(dir, "uevent"), maxDescriptorSize)
	if err != nil {
		info.Err = err
		return info
	}
	if err := parseUevent(string(uevent), &info); err != nil {
		info.Err = err
		return info
	}

	rdesc, err := readLimited(filepath.Join(dir, "report_descriptor"), maxDescriptorSize)
	if err != nil {
		info.Err = err
		return info
	}
	info.Desc, info.Err = ParseDescriptor(rdesc)
	info.HIDPP = info.Err == nil && info.Vendor == VendorLogitech && info.Desc.HasHIDPP()
	return info
}

// readLimited reads a whole file, failing if it is larger than limit bytes.
func readLimited(path string, limit int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, fmt.Errorf("%s: larger than %d bytes", path, limit)
	}
	return data, nil
}

// parseUevent fills Name, Bus, Vendor and Product from the HID_NAME and HID_ID
// lines of a uevent file. Other lines are ignored.
func parseUevent(text string, info *DeviceInfo) error {
	var haveID bool
	for _, line := range strings.Split(text, "\n") {
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch key {
		case "HID_NAME":
			info.Name = val
		case "HID_ID":
			parts := strings.Split(val, ":")
			if len(parts) != 3 {
				return fmt.Errorf("bad HID_ID %q", val)
			}
			var ids [3]uint16
			for i, p := range parts {
				n, err := strconv.ParseUint(p, 16, 16)
				if err != nil {
					return fmt.Errorf("bad HID_ID %q: %w", val, err)
				}
				ids[i] = uint16(n)
			}
			info.Bus, info.Vendor, info.Product = ids[0], ids[1], ids[2]
			haveID = true
		}
	}
	if !haveID {
		return errors.New("uevent has no HID_ID")
	}
	return nil
}
