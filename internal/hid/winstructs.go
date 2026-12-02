//go:build amd64 || arm64

package hid

import (
	"unicode/utf16"
	"unsafe"
)

// Memory layout of the Windows structures used by Enumerate, as documented on
// learn.microsoft.com (field order and types). They are in a file without a
// Windows tag so the sizes can be checked by the tests on any 64-bit system.

// guid is the Windows GUID (syscall.GUID exists only on Windows).
type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type hiddAttributes struct {
	Size          uint32
	VendorID      uint16
	ProductID     uint16
	VersionNumber uint16
}

type hidpCaps struct {
	Usage                     uint16
	UsagePage                 uint16
	InputReportByteLength     uint16
	OutputReportByteLength    uint16
	FeatureReportByteLength   uint16
	Reserved                  [17]uint16
	NumberLinkCollectionNodes uint16
	NumberInputButtonCaps     uint16
	NumberInputValueCaps      uint16
	NumberInputDataIndices    uint16
	NumberOutputButtonCaps    uint16
	NumberOutputValueCaps     uint16
	NumberOutputDataIndices   uint16
	NumberFeatureButtonCaps   uint16
	NumberFeatureValueCaps    uint16
	NumberFeatureDataIndices  uint16
}

type spDeviceInterfaceData struct {
	CbSize             uint32
	InterfaceClassGuid guid
	Flags              uint32
	Reserved           uintptr
}

// spDeviceInterfaceDetailHeader is the fixed part of SP_DEVICE_INTERFACE_DETAIL_DATA_W:
// cbSize, then the NUL-terminated path as UTF-16 at offset detailPathOffset.
// cbSize must be sizeof the C struct (DWORD + WCHAR[1] padded to 4 = 8 on
// 64-bit; derived from the C layout, not stated on the Microsoft page).
const (
	detailCbSize     = 8
	detailPathOffset = 4
)

// Sizes computed from the C layout: HIDD_ATTRIBUTES 12, HIDP_CAPS 64,
// SP_DEVICE_INTERFACE_DATA 32.
var (
	_ [12 - unsafe.Sizeof(hiddAttributes{})]byte
	_ [unsafe.Sizeof(hiddAttributes{}) - 12]byte
	_ [64 - unsafe.Sizeof(hidpCaps{})]byte
	_ [unsafe.Sizeof(hidpCaps{}) - 64]byte
	_ [32 - unsafe.Sizeof(spDeviceInterfaceData{})]byte
	_ [unsafe.Sizeof(spDeviceInterfaceData{}) - 32]byte
)

// pathFromDetail reads the device path out of a SP_DEVICE_INTERFACE_DETAIL_DATA_W
// buffer (cbSize in the first 4 bytes, then UTF-16 up to the first NUL, or up
// to the end of the buffer if there is none).
func pathFromDetail(buf []uint32) string {
	if len(buf) < 2 {
		return ""
	}
	chars := unsafe.Slice((*uint16)(unsafe.Add(unsafe.Pointer(&buf[0]), detailPathOffset)), (len(buf)*4-detailPathOffset)/2)
	for i, c := range chars {
		if c == 0 {
			chars = chars[:i]
			break
		}
	}
	return string(utf16.Decode(chars))
}
