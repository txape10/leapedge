//go:build amd64 || arm64

package tray

import (
	"testing"
	"unsafe"
)

// Offsets worked out from the C layout on 64-bit Windows (8-byte handles,
// 4-byte GUID alignment).
func TestLayouts(t *testing.T) {
	var n notifyIconDataW
	var w wndClassExW
	var m msg
	for _, c := range []struct {
		name      string
		got, want uintptr
	}{
		{"NOTIFYICONDATAW.hWnd", unsafe.Offsetof(n.hWnd), 8},
		{"NOTIFYICONDATAW.uID", unsafe.Offsetof(n.uID), 16},
		{"NOTIFYICONDATAW.uFlags", unsafe.Offsetof(n.uFlags), 20},
		{"NOTIFYICONDATAW.uCallbackMessage", unsafe.Offsetof(n.uCallbackMessage), 24},
		{"NOTIFYICONDATAW.hIcon", unsafe.Offsetof(n.hIcon), 32},
		{"NOTIFYICONDATAW.szTip", unsafe.Offsetof(n.szTip), 40},
		{"NOTIFYICONDATAW.dwState", unsafe.Offsetof(n.dwState), 296},
		{"NOTIFYICONDATAW.szInfo", unsafe.Offsetof(n.szInfo), 304},
		{"NOTIFYICONDATAW.uVersion", unsafe.Offsetof(n.uVersion), 816},
		{"NOTIFYICONDATAW.szInfoTitle", unsafe.Offsetof(n.szInfoTitle), 820},
		{"NOTIFYICONDATAW.dwInfoFlags", unsafe.Offsetof(n.dwInfoFlags), 948},
		{"NOTIFYICONDATAW.guidItem", unsafe.Offsetof(n.guidItem), 952},
		{"NOTIFYICONDATAW.hBalloonIcon", unsafe.Offsetof(n.hBalloonIcon), 968},
		{"WNDCLASSEXW.lpfnWndProc", unsafe.Offsetof(w.lpfnWndProc), 8},
		{"WNDCLASSEXW.cbClsExtra", unsafe.Offsetof(w.cbClsExtra), 16},
		{"WNDCLASSEXW.hInstance", unsafe.Offsetof(w.hInstance), 24},
		{"WNDCLASSEXW.lpszClassName", unsafe.Offsetof(w.lpszClassName), 64},
		{"WNDCLASSEXW.hIconSm", unsafe.Offsetof(w.hIconSm), 72},
		{"MSG.message", unsafe.Offsetof(m.message), 8},
		{"MSG.wParam", unsafe.Offsetof(m.wParam), 16},
		{"MSG.lParam", unsafe.Offsetof(m.lParam), 24},
		{"MSG.time", unsafe.Offsetof(m.time), 32},
		{"MSG.pt", unsafe.Offsetof(m.pt), 36},
		{"MSG.lPrivate", unsafe.Offsetof(m.lPrivate), 44},
	} {
		if c.got != c.want {
			t.Errorf("%s en %d, debería estar en %d", c.name, c.got, c.want)
		}
	}
}
