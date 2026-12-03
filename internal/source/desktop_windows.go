package source

import (
	"fmt"
	"sync"
	"syscall"
	"unsafe"

	"github.com/txape10/leapedge/internal/edge"
	"github.com/txape10/leapedge/internal/winsys"
)

// POINT and RECT (two and four LONG).
type winPoint struct{ X, Y int32 }
type winRect struct{ Left, Top, Right, Bottom int32 }

var (
	userOnce sync.Once
	userErr  error

	procGetCursorPos, procGetAsyncKeyState, procEnumDisplayMonitors,
	procSetDpiContext, procSetDPIAware,
	procOpenInputDesktop, procGetUserObjectInformation, procCloseDesktop *syscall.LazyProc

	monMu    sync.Mutex
	monFound []edge.Rect
	// One callback for the whole process: Go never frees them.
	monCallback = syscall.NewCallback(func(_, _ uintptr, r *winRect, _ uintptr) uintptr {
		monFound = append(monFound, edge.Rect{
			X: int(r.Left), Y: int(r.Top), W: int(r.Right - r.Left), H: int(r.Bottom - r.Top),
		})
		return 1 // go on
	})
)

func loadUser32() error {
	userOnce.Do(func() {
		var p []*syscall.LazyProc
		p, userErr = winsys.Procs("user32.dll", "GetCursorPos", "GetAsyncKeyState",
			"EnumDisplayMonitors", "SetProcessDpiAwarenessContext", "SetProcessDPIAware",
			"OpenInputDesktop", "GetUserObjectInformationW", "CloseDesktop")
		if userErr == nil {
			procGetCursorPos, procGetAsyncKeyState, procEnumDisplayMonitors = p[0], p[1], p[2]
			procSetDpiContext, procSetDPIAware = p[3], p[4]
			procOpenInputDesktop, procGetUserObjectInformation, procCloseDesktop = p[5], p[6], p[7]
		}
	})
	return userErr
}

// dpiPerMonitorV2 is DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2, ((HANDLE)-4).
const dpiPerMonitorV2 = ^uintptr(3)

// SetDPIAwareness makes the process per-monitor DPI aware (v2), so that the
// cursor and the monitors come in the same pixels whatever the scaling. It must
// run before any other call to user32. It returns a short description of the
// mode obtained.
func SetDPIAwareness() (string, error) {
	if err := loadUser32(); err != nil {
		return "", err
	}
	if r, _, err := procSetDpiContext.Call(dpiPerMonitorV2); r == 0 {
		if err == syscall.ERROR_ACCESS_DENIED {
			return "ya fijado antes (sin cambiar)", nil
		}
		if r, _, _ := procSetDPIAware.Call(); r != 0 {
			return fmt.Sprintf("del sistema (por monitor v2 falló: %v); con escalas distintas por pantalla puede fallar", err), nil
		}
		return "", fmt.Errorf("no se pudo fijar el modo de escalado: %w", err)
	}
	return "por monitor v2", nil
}

const (
	desktopReadObjects = 0x0001 // DESKTOP_READOBJECTS
	uoiName            = 2      // UOI_NAME
)

// inputDesktopIsDefault reports whether the desktop that receives the input is
// the user's normal one. GetCursorPos still answers, now and then, while the
// lock screen is up, so this is what keeps the lock screen from counting.
// Any failure counts as not default.
func inputDesktopIsDefault() bool {
	h, _, _ := procOpenInputDesktop.Call(0, 0, desktopReadObjects)
	if h == 0 {
		return false
	}
	defer procCloseDesktop.Call(h)
	var name [64]uint16
	r, _, _ := procGetUserObjectInformation.Call(h, uoiName,
		uintptr(unsafe.Pointer(&name[0])), unsafe.Sizeof(name), 0)
	return r != 0 && isDefaultDesktop(syscall.UTF16ToString(name[:]))
}

// CursorPos returns the pointer position; ok is false when Windows does not
// give it, the input goes to another desktop (UAC prompt) or the session is not
// clearly unlocked. The lock screen of Windows 11 stays on the Default desktop
// and GetCursorPos answers there now and then, so the session check is needed.
func CursorPos() (x, y int, ok bool) {
	if loadUser32() != nil || !inputDesktopIsDefault() || !sessionUnlocked() {
		return 0, 0, false
	}
	var p winPoint
	if r, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&p))); r == 0 {
		return 0, 0, false
	}
	return int(p.X), int(p.Y), true
}

// MouseButtonDown reports whether one of MouseButtonKeys is down. Windows
// checks the physical buttons, so a left-handed setting does not matter.
func MouseButtonDown() bool {
	if loadUser32() != nil {
		return false
	}
	for _, vk := range MouseButtonKeys {
		if r, _, _ := procGetAsyncKeyState.Call(uintptr(vk)); r&0x8000 != 0 {
			return true
		}
	}
	return false
}

// Monitors lists the monitors in virtual-screen coordinates.
func Monitors() ([]edge.Rect, error) {
	if err := loadUser32(); err != nil {
		return nil, err
	}
	monMu.Lock()
	defer monMu.Unlock()
	monFound = nil
	if r, _, err := procEnumDisplayMonitors.Call(0, 0, monCallback, 0); r == 0 {
		if err == syscall.Errno(0) {
			return nil, fmt.Errorf("EnumDisplayMonitors falló sin código de error")
		}
		return nil, fmt.Errorf("EnumDisplayMonitors: %w", err)
	}
	return monFound, nil
}
