//go:build linux

package switcher

import (
	"errors"
	"fmt"
	"strings"

	"github.com/txape10/leapedge/internal/hid"
)

// PickDevice chooses the one Logitech HID++ device to talk to. With a non-empty
// path only that node is accepted, and only if it is such a device.
func PickDevice(devs []hid.DeviceInfo, path string) (hid.DeviceInfo, error) {
	var found []hid.DeviceInfo
	var unreadable []string
	for _, d := range devs {
		if path != "" && d.Path == path && d.Err != nil {
			return hid.DeviceInfo{}, fmt.Errorf("%s: no se pudo leer: %w", path, d.Err)
		}
		if d.Err != nil {
			unreadable = append(unreadable, fmt.Sprintf("%s: %v", d.Path, d.Err))
		}
		if d.HIDPP && (path == "" || d.Path == path) {
			found = append(found, d)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		if path != "" {
			return hid.DeviceInfo{}, fmt.Errorf("%s no es un dispositivo Logitech con HID++", path)
		}
		msg := "no hay ningún dispositivo Logitech con HID++ (¿ratón conectado por Bluetooth a este equipo?)"
		if len(unreadable) > 0 {
			msg += "; nodos que no se pudieron leer: " + strings.Join(unreadable, "; ")
		}
		return hid.DeviceInfo{}, errors.New(msg)
	}
	var names []string
	for _, d := range found {
		names = append(names, fmt.Sprintf("%s (%s)", d.Path, d.Name))
	}
	return hid.DeviceInfo{}, fmt.Errorf("hay varios dispositivos, elige uno con -dispositivo: %s", strings.Join(names, ", "))
}
