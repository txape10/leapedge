//go:build windows && (amd64 || arm64)

package hid

import (
	"errors"
	"fmt"
	"sync"
	"syscall"
	"unsafe"
)

// hid.dll and setupapi.dll are not in the list of DLLs that package syscall
// loads from System32 only, so a plain NewLazyDLL("hid.dll") would also search
// the folder of the .exe. They are loaded by absolute path instead.

var (
	apiOnce sync.Once
	apiErr  error

	procHidGetHidGuid         *syscall.LazyProc
	procHidGetAttributes      *syscall.LazyProc
	procHidGetPreparsedData   *syscall.LazyProc
	procHidFreePreparsedData  *syscall.LazyProc
	procHidpGetCaps           *syscall.LazyProc
	procSetupGetClassDevs     *syscall.LazyProc
	procSetupEnumInterfaces   *syscall.LazyProc
	procSetupGetInterfaceInfo *syscall.LazyProc
	procSetupDestroyList      *syscall.LazyProc
)

const (
	digcfPresent         = 0x2  // DIGCF_PRESENT (value from the SDK, not on the Learn page)
	digcfDeviceInterface = 0x10 // DIGCF_DEVICEINTERFACE (same)
	errNoMoreItems       = syscall.Errno(259)
	errSharingViolation  = syscall.Errno(32)
	hidpStatusSuccess    = 0x00110000 // HIDP_STATUS_SUCCESS (value from the SDK, not on the Learn page)
)

func systemDirectory() (string, error) {
	// kernel32 is in package syscall's System32-only list.
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemDirectoryW")
	if err := proc.Find(); err != nil {
		return "", err
	}
	buf := make([]uint16, 260)
	n, _, _ := proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || int(n) >= len(buf) {
		return "", errors.New("GetSystemDirectoryW failed")
	}
	return syscall.UTF16ToString(buf[:n]), nil
}

// loadAPI finds every function once; a missing one is an error, not a panic.
func loadAPI() error {
	apiOnce.Do(func() {
		dir, err := systemDirectory()
		if err != nil {
			apiErr = err
			return
		}
		hidDLL := syscall.NewLazyDLL(dir + `\hid.dll`)
		setupDLL := syscall.NewLazyDLL(dir + `\setupapi.dll`)
		procs := []struct {
			dst  **syscall.LazyProc
			dll  *syscall.LazyDLL
			name string
		}{
			{&procHidGetHidGuid, hidDLL, "HidD_GetHidGuid"},
			{&procHidGetAttributes, hidDLL, "HidD_GetAttributes"},
			{&procHidGetPreparsedData, hidDLL, "HidD_GetPreparsedData"},
			{&procHidFreePreparsedData, hidDLL, "HidD_FreePreparsedData"},
			{&procHidpGetCaps, hidDLL, "HidP_GetCaps"},
			{&procSetupGetClassDevs, setupDLL, "SetupDiGetClassDevsW"},
			{&procSetupEnumInterfaces, setupDLL, "SetupDiEnumDeviceInterfaces"},
			{&procSetupGetInterfaceInfo, setupDLL, "SetupDiGetDeviceInterfaceDetailW"},
			{&procSetupDestroyList, setupDLL, "SetupDiDestroyDeviceInfoList"},
		}
		for _, p := range procs {
			proc := p.dll.NewProc(p.name)
			if err := proc.Find(); err != nil {
				apiErr = fmt.Errorf("falta %s: %w", p.name, err)
				return
			}
			*p.dst = proc
		}
	})
	return apiErr
}

// errnoOf returns the error code Call reported (0 when there is none).
func errnoOf(err error) syscall.Errno {
	var e syscall.Errno
	if errors.As(err, &e) {
		return e
	}
	return 0
}
