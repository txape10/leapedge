//go:build windows && (amd64 || arm64)

package switcher

import (
	"fmt"

	"github.com/txape10/leapedge/internal/hid"
)

const permissionHint = "¿otro programa lo tiene abierto?"

// deviceLabel names the device in errors, which reach the log. The Windows
// path carries an identifier of the mouse, so only the IDs are shown.
func deviceLabel(dev hid.DeviceInfo) string {
	return fmt.Sprintf("%04X:%04X", dev.Vendor, dev.Product)
}
