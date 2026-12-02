//go:build windows && (amd64 || arm64)

package hid

import (
	"fmt"
	"syscall"
	"unsafe"
)

// Enumerate lists the present HID collections. It opens each one with no access
// rights (so it never touches its reports) only to read its attributes, usage
// page and report lengths. A collection that cannot be read is returned with
// Err set instead of failing the whole listing.
func Enumerate() ([]DeviceInfo, error) {
	if err := loadAPI(); err != nil {
		return nil, err
	}
	var hidGUID guid
	procHidGetHidGuid.Call(uintptr(unsafe.Pointer(&hidGUID)))

	set, _, err := procSetupGetClassDevs.Call(uintptr(unsafe.Pointer(&hidGUID)), 0, 0, digcfPresent|digcfDeviceInterface)
	if syscall.Handle(set) == syscall.InvalidHandle {
		return nil, fmt.Errorf("SetupDiGetClassDevsW: %w", err)
	}
	defer procSetupDestroyList.Call(set)

	var devices []DeviceInfo
	for i := 0; ; i++ {
		var data spDeviceInterfaceData
		data.CbSize = uint32(unsafe.Sizeof(data))
		r, _, err := procSetupEnumInterfaces.Call(set, 0, uintptr(unsafe.Pointer(&hidGUID)), uintptr(i), uintptr(unsafe.Pointer(&data)))
		if r == 0 {
			if errnoOf(err) == errNoMoreItems {
				return devices, nil
			}
			return devices, fmt.Errorf("SetupDiEnumDeviceInterfaces: %w", err)
		}
		path, err := interfacePath(set, &data)
		if err != nil {
			devices = append(devices, DeviceInfo{Err: err})
			continue
		}
		devices = append(devices, readCollection(path))
	}
}

// interfacePath asks twice, as the documentation says: first for the size,
// then for the data.
func interfacePath(set uintptr, data *spDeviceInterfaceData) (string, error) {
	var size uint32
	r, _, err := procSetupGetInterfaceInfo.Call(set, uintptr(unsafe.Pointer(data)), 0, 0, uintptr(unsafe.Pointer(&size)), 0)
	if r != 0 || errnoOf(err) != syscall.ERROR_INSUFFICIENT_BUFFER || size <= detailPathOffset {
		return "", fmt.Errorf("SetupDiGetDeviceInterfaceDetailW (tamaño): %w", err)
	}
	buf := make([]uint32, (size+3)/4) // 4-byte aligned
	buf[0] = detailCbSize
	r, _, err = procSetupGetInterfaceInfo.Call(set, uintptr(unsafe.Pointer(data)), uintptr(unsafe.Pointer(&buf[0])), uintptr(size), uintptr(unsafe.Pointer(&size)), 0)
	if r == 0 {
		return "", fmt.Errorf("SetupDiGetDeviceInterfaceDetailW: %w", err)
	}
	return pathFromDetail(buf), nil
}

func readCollection(path string) DeviceInfo {
	info := DeviceInfo{Path: path}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		info.Err = err
		return info
	}
	h, err := syscall.CreateFile(p, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		info.Err = fmt.Errorf("CreateFile: %w", err)
		return info
	}
	defer syscall.CloseHandle(h)

	attr := hiddAttributes{Size: uint32(unsafe.Sizeof(hiddAttributes{}))}
	if r, _, err := procHidGetAttributes.Call(uintptr(h), uintptr(unsafe.Pointer(&attr))); byte(r) == 0 {
		info.Err = fmt.Errorf("HidD_GetAttributes: %w", err)
		return info
	}
	info.Vendor, info.Product = attr.VendorID, attr.ProductID

	var pre uintptr
	if r, _, err := procHidGetPreparsedData.Call(uintptr(h), uintptr(unsafe.Pointer(&pre))); byte(r) == 0 {
		info.Err = fmt.Errorf("HidD_GetPreparsedData: %w", err)
		return info
	}
	defer procHidFreePreparsedData.Call(pre)
	var caps hidpCaps
	if st, _, _ := procHidpGetCaps.Call(pre, uintptr(unsafe.Pointer(&caps))); uint32(st) != hidpStatusSuccess {
		info.Err = fmt.Errorf("HidP_GetCaps: estado 0x%08X", uint32(st))
		return info
	}
	info.UsagePage, info.InputLen, info.OutputLen = caps.UsagePage, caps.InputReportByteLength, caps.OutputReportByteLength
	info.HIDPP = isHIDPPCollection(info.Vendor, info.UsagePage, info.InputLen, info.OutputLen)

	// No product string: HidD_GetProductString has no timeout and could hang on a
	// mouse that is on another channel. The name is just the IDs.
	info.Name = fmt.Sprintf("%04X:%04X", info.Vendor, info.Product)
	return info
}
