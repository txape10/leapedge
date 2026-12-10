//go:build windows && (amd64 || arm64)

package tray

import (
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/txape10/leapedge/internal/config"
	"github.com/txape10/leapedge/internal/winsys"
)

// Values from learn.microsoft.com; the ones Learn gives no number for come
// from Wine's winuser.rh (WM_NULL, WM_ENDSESSION, WM_WTSSESSION_CHANGE,
// IDI_APPLICATION) or mingw-w64's wtsapi32.h (NOTIFY_FOR_THIS_SESSION).
const (
	wmNull               = 0x0000
	wmDestroy            = 0x0002
	wmClose              = 0x0010
	wmEndSession         = 0x0016
	wmLButtonUp          = 0x0202
	wmRButtonUp          = 0x0205
	wmWTSSessionChange   = 0x02B1
	wmApp                = 0x8000
	wmTrayIcon           = wmApp + 1
	wmAnnounce           = wmApp + 2
	wmNotice             = wmApp + 3
	nimAdd               = 0
	nimModify            = 1
	nimDelete            = 2
	nifMessage           = 0x1
	nifIcon              = 0x2
	nifTip               = 0x4
	tpmRightButton       = 0x0002
	tpmNoNotify          = 0x0080
	tpmReturnCmd         = 0x0100
	wsExToolWindow       = 0x80
	idiApplication       = 32512
	smCxSmIcon           = 49
	iconVersion          = 0x00030000 // dwVer of CreateIconFromResourceEx
	lrDefaultColor       = 0
	notifyForThisSession = 0
	mbOK                 = 0x0
	mbIconError          = 0x10
	mbIconWarning        = 0x30
	mbSetForeground      = 0x10000
	iconID               = 1
	wtsTries             = 30 // one second apart
)

// Options connects the icon with the service.
type Options struct {
	Enabled  *atomic.Bool    // the switch read by the poller; starts as it is
	Channels config.Channels // the channels in force at start
	// Set asks the service to change the channels; false if it could not be
	// queued. The menu shows the change when Announce confirms it.
	Set    func(config.Channels) bool
	Notice string          // shown in a dialog once the icon is up, if not empty
	Logger *slog.Logger    // where switch changes are written
	Stop   func()          // stops the service; called once, on the GUI thread
	Done   <-chan struct{} // closed when the service ends on its own
}

var (
	loadOnce sync.Once
	loadErr  error

	registerClassEx, createWindowEx, defWindowProc, destroyWindow *syscall.LazyProc
	getMessage, translateMessage, dispatchMessage, postMessage    *syscall.LazyProc
	postQuitMessage, registerWindowMessage, loadIcon              *syscall.LazyProc
	createPopupMenu, appendMenu, trackPopupMenu, destroyMenu      *syscall.LazyProc
	setForegroundWindow, getCursorPos, messageBox                 *syscall.LazyProc
	shellNotifyIcon, wtsRegister, wtsUnregister, getModuleHandle  *syscall.LazyProc
	createIconFromResourceEx, destroyIcon, getSystemMetrics       *syscall.LazyProc
	getSystemMetricsForDpi, getDpiForWindow                       *syscall.LazyProc // nil before Windows 10 1607
	wndProcPtr                                                    uintptr
)

func load() error {
	loadOnce.Do(func() {
		u, err := winsys.Procs("user32.dll", "RegisterClassExW", "CreateWindowExW", "DefWindowProcW",
			"DestroyWindow", "GetMessageW", "TranslateMessage", "DispatchMessageW", "PostMessageW",
			"PostQuitMessage", "RegisterWindowMessageW", "LoadIconW", "CreatePopupMenu", "AppendMenuW",
			"TrackPopupMenu", "DestroyMenu", "SetForegroundWindow", "GetCursorPos", "MessageBoxW")
		if err != nil {
			loadErr = err
			return
		}
		registerClassEx, createWindowEx, defWindowProc, destroyWindow = u[0], u[1], u[2], u[3]
		getMessage, translateMessage, dispatchMessage, postMessage = u[4], u[5], u[6], u[7]
		postQuitMessage, registerWindowMessage, loadIcon = u[8], u[9], u[10]
		createPopupMenu, appendMenu, trackPopupMenu, destroyMenu = u[11], u[12], u[13], u[14]
		setForegroundWindow, getCursorPos, messageBox = u[15], u[16], u[17]

		s, err := winsys.Procs("shell32.dll", "Shell_NotifyIconW")
		if err != nil {
			loadErr = err
			return
		}
		shellNotifyIcon = s[0]
		w, err := winsys.Procs("wtsapi32.dll", "WTSRegisterSessionNotification", "WTSUnRegisterSessionNotification")
		if err != nil {
			loadErr = err
			return
		}
		wtsRegister, wtsUnregister = w[0], w[1]
		k, err := winsys.Procs("kernel32.dll", "GetModuleHandleW")
		if err != nil {
			loadErr = err
			return
		}
		getModuleHandle = k[0]
		i, err := winsys.Procs("user32.dll", "CreateIconFromResourceEx", "DestroyIcon", "GetSystemMetrics")
		if err != nil {
			loadErr = err
			return
		}
		createIconFromResourceEx, destroyIcon, getSystemMetrics = i[0], i[1], i[2]
		if d, err := winsys.Procs("user32.dll", "GetSystemMetricsForDpi", "GetDpiForWindow"); err == nil {
			getSystemMetricsForDpi, getDpiForWindow = d[0], d[1]
		}
		// Callbacks are never freed and limited in number: only one, ever.
		wndProcPtr = syscall.NewCallback(wndProc)
	})
	return loadErr
}

// MessageBox shows text in a dialog; leapedgew.exe has no console.
func MessageBox(text string, warning bool) {
	if load() != nil {
		return
	}
	t, err1 := syscall.UTF16PtrFromString(text)
	c, err2 := syscall.UTF16PtrFromString("LeapEdge")
	if err1 != nil || err2 != nil {
		return
	}
	flags := uintptr(mbOK | mbSetForeground | mbIconError)
	if warning {
		flags = mbOK | mbSetForeground | mbIconWarning
	}
	messageBox.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), flags)
}

// GUI state. Only the GUI thread touches it (WndProc runs there too), except
// opts.Enabled and liveHwnd, which are atomic, and the announcement.
var (
	opts           Options
	hwnd           uintptr
	shown          config.Channels // what the menu shows: the service's last word
	sent           config.Channels // base for the next change: shown, or the last one asked since
	stopped        bool            // shutdown has run
	inBox          bool            // a MessageBox is up (its modal loop re-enters wndProc)
	taskbarCreated uintptr
	nid            notifyIconDataW
	stopOnce       sync.Once
	running        atomic.Bool
	quitOnDestroy  = true

	liveHwnd atomic.Uintptr // hwnd for Announce, 0 when there is no window
	annMu    sync.Mutex
	ann      struct {
		pending bool
		ch      config.Channels
		err     error
	}
)

// Announce is service.Deps.Announce for the tray: it hands the channels in
// force (and why a change was not applied, if so) to the GUI thread. Safe from
// any goroutine.
func Announce(ch config.Channels, err error) {
	annMu.Lock()
	ann.pending, ann.ch = true, ch
	if err != nil {
		ann.err = err
	}
	annMu.Unlock()
	if h := liveHwnd.Load(); h != 0 {
		postMessage.Call(h, wmAnnounce, 0, 0)
	}
}

// Run shows the icon and runs the message loop until Exit, the end of the
// Windows session or the end of the service. It always calls o.Stop before
// returning without error.
func Run(o Options) error {
	if err := load(); err != nil {
		return err
	}
	if !running.CompareAndSwap(false, true) {
		return errors.New("la bandeja ya está en marcha")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	opts = o
	shown, sent = o.Channels, o.Channels
	inst, _, _ := getModuleHandle.Call(0)
	className, _ := syscall.UTF16PtrFromString("LeapEdgeTray")
	title, _ := syscall.UTF16PtrFromString("LeapEdge")
	tbName, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	taskbarCreated, _, _ = registerWindowMessage.Call(uintptr(unsafe.Pointer(tbName))) // 0 on failure: never matches

	icon, _, err := loadIcon.Call(0, idiApplication) // shared icon: never destroyed
	if icon == 0 {
		return fmt.Errorf("LoadIconW: %w", err)
	}
	genericIcon = icon
	wc := wndClassExW{lpfnWndProc: wndProcPtr, hInstance: inst, lpszClassName: className}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	if r, _, err := registerClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return fmt.Errorf("RegisterClassExW: %w", err)
	}
	// A hidden top-level window: message-only windows get no broadcasts, and
	// TaskbarCreated is one.
	h, _, err := createWindowEx.Call(wsExToolWindow, uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)), 0, 0, 0, 0, 0, 0, 0, inst, 0)
	if h == 0 {
		return fmt.Errorf("CreateWindowExW: %w", err)
	}
	hwnd = h
	liveHwnd.Store(h)
	// It fails while Terminal Services is not ready yet (Learn), which can
	// happen at logon: retry for a while.
	for try := 1; ; try++ {
		r, _, err := wtsRegister.Call(hwnd, notifyForThisSession)
		if r != 0 {
			break
		}
		if try == wtsTries {
			// No WM_QUIT: it would close the dialog that shows this error.
			quitOnDestroy = false
			destroyWindow.Call(hwnd) // WM_DESTROY stops the service
			return fmt.Errorf("WTSRegisterSessionNotification: %w", err)
		}
		time.Sleep(time.Second)
	}

	iconOnH, iconOffH, iconsOwned = makeIcons()
	nid = notifyIconDataW{hWnd: hwnd, uID: iconID, uFlags: nifMessage | nifIcon | nifTip,
		uCallbackMessage: wmTrayIcon, hIcon: currentIcon()}
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	fillTip(&nid.szTip, Tooltip(opts.Enabled.Load(), Ready(shown)))
	if !notify(nimAdd) {
		// Explorer may not be ready yet at logon: TaskbarCreated will come.
		opts.Logger.Warn("no se pudo añadir el icono; se reintentará cuando arranque la barra de tareas")
	}

	if opts.Notice != "" {
		postMessage.Call(h, wmNotice, 0, 0)
	}
	go func() {
		<-opts.Done
		postMessage.Call(h, wmClose, 0, 0) // fails harmlessly if the window is gone
	}()

	var m msg
	for {
		r, _, err := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		switch int32(r) {
		case 0:
			return nil
		case -1:
			shutdown()
			return fmt.Errorf("GetMessageW: %w", err)
		}
		translateMessage.Call(uintptr(unsafe.Pointer(&m)))
		dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func notify(op uintptr) bool {
	r, _, _ := shellNotifyIcon.Call(op, uintptr(unsafe.Pointer(&nid)))
	return r != 0
}

// setState shows on the icon whether the jump is on and configured.
func setState() {
	nid.uFlags = nifIcon | nifTip
	nid.hIcon = currentIcon()
	fillTip(&nid.szTip, Tooltip(opts.Enabled.Load(), Ready(shown)))
	notify(nimModify)
}

// shutdown stops the service and removes the icon, once.
func shutdown() {
	stopOnce.Do(func() {
		stopped = true
		opts.Stop()
		wtsUnregister.Call(hwnd)
		notify(nimDelete)
		freeIcons(iconOnH, iconOffH, iconsOwned)
		iconOnH, iconOffH, iconsOwned = genericIcon, genericIcon, false
	})
}

// Icons of the notification area: blue when the jump is on, gray when off.
// They are created at the small-icon size for the DPI of the window and,
// unlike the generic one, destroyed when no longer shown.
var (
	genericIcon       uintptr // IDI_APPLICATION, if ours cannot be made
	iconOnH, iconOffH uintptr
	iconsOwned        bool
)

func currentIcon() uintptr {
	if opts.Enabled.Load() {
		return iconOnH
	}
	return iconOffH
}

func makeIcons() (on, off uintptr, owned bool) {
	size := smallIconSize()
	on, off = makeIcon(iconOn, size), makeIcon(iconOff, size)
	if on != 0 && off != 0 {
		return on, off, true
	}
	freeIcons(on, off, true)
	opts.Logger.Warn("no se pudo crear el icono de LeapEdge; uso el genérico", "tamaño", size)
	return genericIcon, genericIcon, false
}

func makeIcon(ico []byte, size int) uintptr {
	bits, _, err := pickIcon(ico, size)
	if err != nil {
		return 0
	}
	// A fresh allocation: the resource bits must be DWORD-aligned, and inside
	// the .ico they may not be.
	buf := append([]byte(nil), bits...)
	h, _, _ := createIconFromResourceEx.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 1,
		iconVersion, uintptr(size), uintptr(size), lrDefaultColor)
	return h
}

func freeIcons(on, off uintptr, owned bool) {
	if !owned {
		return
	}
	for _, h := range []uintptr{on, off} {
		if h != 0 {
			destroyIcon.Call(h)
		}
	}
}

// smallIconSize is SM_CXSMICON for the DPI of the window (the process is
// per-monitor aware), 16 if Windows does not say.
func smallIconSize() int {
	if getSystemMetricsForDpi != nil {
		if dpi, _, _ := getDpiForWindow.Call(hwnd); dpi != 0 {
			if n, _, _ := getSystemMetricsForDpi.Call(smCxSmIcon, dpi); int32(n) > 0 {
				return int(int32(n))
			}
		}
	}
	if n, _, _ := getSystemMetrics.Call(smCxSmIcon); int32(n) > 0 {
		return int(int32(n))
	}
	return 16
}

func wndProc(h, message, wParam, lParam uintptr) uintptr {
	switch message {
	case wmTrayIcon:
		if lParam == wmRButtonUp || lParam == wmLButtonUp {
			showMenu(h)
		}
		return 0
	case wmWTSSessionChange:
		if SessionDisables(wParam) && opts.Enabled.Swap(false) {
			setState()
			opts.Logger.Info("sesión bloqueada: salto desactivado")
		}
		return 0
	case wmEndSession:
		if wParam != 0 { // Windows may end the process once this returns
			shutdown()
		}
		return 0
	case wmAnnounce:
		annMu.Lock()
		pending, ch, err := ann.pending, ann.ch, ann.err
		ann.pending, ann.err = false, nil
		annMu.Unlock()
		if pending {
			shown, sent = ch, ch
			setState()
		}
		if err != nil && !inBox {
			inBox = true
			MessageBox(ErrorText(err), true)
			inBox = false
		}
		return 0
	case wmNotice:
		if !inBox {
			inBox = true
			MessageBox(opts.Notice, true)
			inBox = false
		}
		return 0
	case wmClose:
		shutdown() // before DestroyWindow: WTSUnRegister must precede it
		destroyWindow.Call(h)
		return 0
	case wmDestroy:
		liveHwnd.Store(0)
		shutdown()
		if quitOnDestroy {
			postQuitMessage.Call(0)
		}
		return 0
	}
	if taskbarCreated != 0 && message == taskbarCreated {
		if stopped { // the icon was removed for good (end of the session)
			return 0
		}
		// Explorer restarted (or the DPI changed and the icon is still there).
		oldOn, oldOff, oldOwned := iconOnH, iconOffH, iconsOwned
		iconOnH, iconOffH, iconsOwned = makeIcons() // the DPI may have changed
		nid.uFlags = nifMessage | nifIcon | nifTip
		nid.hIcon = currentIcon()
		if !notify(nimAdd) {
			notify(nimModify)
		}
		freeIcons(oldOn, oldOff, oldOwned)
		return 0
	}
	r, _, _ := defWindowProc.Call(h, message, wParam, lParam)
	return r
}

func showMenu(h uintptr) {
	menu, _, _ := createPopupMenu.Call()
	if menu == 0 {
		return
	}
	defer destroyMenu.Call(menu) // recursive: also the submenus attached
	if !appendItems(menu, menuItems(opts.Enabled.Load(), shown)) {
		return
	}
	var pt point
	getCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	// Without the foreground window the menu would not close on a click
	// outside (TrackPopupMenu, Remarks).
	setForegroundWindow.Call(h)
	cmd, _, _ := trackPopupMenu.Call(menu, tpmReturnCmd|tpmNoNotify|tpmRightButton,
		uintptr(pt.x), uintptr(pt.y), 0, h, 0)
	postMessage.Call(h, wmNull, 0, 0)

	switch cmd {
	case 0:
	case idToggle:
		on := !opts.Enabled.Load()
		opts.Enabled.Store(on)
		setState()
		if on {
			opts.Logger.Info("activado desde la bandeja")
		} else {
			opts.Logger.Info("desactivado desde la bandeja")
		}
	case idExit:
		postMessage.Call(h, wmClose, 0, 0)
	default:
		// From sent, not shown: a second change asked before the service
		// confirms the first must not undo it.
		if next, ok := pick(cmd, sent); ok {
			if opts.Set(next) {
				sent = next
			} else {
				opts.Logger.Warn("cambio de canales descartado: el servicio está ocupado")
			}
		}
	}
}

// appendItems fills menu, with a new popup menu for each submenu.
func appendItems(menu uintptr, items []item) bool {
	for _, it := range items {
		var label *uint16 // nil for the separator
		if it.label != "" {
			p, err := syscall.UTF16PtrFromString(it.label)
			if err != nil {
				return false
			}
			label = p
		}
		id := it.id
		if it.flags&mfPopup != 0 {
			sub, _, _ := createPopupMenu.Call()
			if sub == 0 {
				return false
			}
			if !appendItems(sub, it.sub) {
				destroyMenu.Call(sub)
				return false
			}
			id = sub // with MF_POPUP the id is the submenu handle
		}
		// The conversion inside the call keeps label alive during it.
		if r, _, _ := appendMenu.Call(menu, it.flags, id, uintptr(unsafe.Pointer(label))); r == 0 {
			if it.flags&mfPopup != 0 {
				destroyMenu.Call(id) // not attached: not destroyed with menu
			}
			return false
		}
	}
	return true
}
