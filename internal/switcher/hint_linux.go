//go:build linux

package switcher

import "github.com/txape10/leapedge/internal/hid"

const permissionHint = "¿regla udev?"

// deviceLabel names the device in errors, which reach the log.
func deviceLabel(dev hid.DeviceInfo) string { return dev.Path }
