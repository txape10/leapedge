// Package tray is the notification-area icon of leapedgew.exe: an on/off
// switch for the jump and an exit. The texts, the menu and the rule for
// session changes are portable, so they are tested on any system.
package tray

import "unicode/utf16"

// Values from learn.microsoft.com (WM_WTSSESSION_CHANGE, AppendMenuW).
const (
	wtsConsoleDisconnect = 0x2
	wtsRemoteDisconnect  = 0x4
	wtsSessionLock       = 0x7

	mfString    = 0x0
	mfChecked   = 0x8
	mfSeparator = 0x800
)

// Menu item identifiers (0 means "nothing chosen" for TrackPopupMenu).
const (
	idToggle = 1
	idExit   = 2
)

const tipLen = 128 // szTip of NOTIFYICONDATAW, in WCHARs, with the final NUL

// Tooltip is the text shown when the pointer rests on the icon.
func Tooltip(on bool) string {
	if on {
		return "LeapEdge: activado"
	}
	return "LeapEdge: desactivado"
}

// fillTip writes s as UTF-16 into dst, cut to leave room for the NUL, and
// clears the rest.
func fillTip(dst *[tipLen]uint16, s string) {
	u := utf16.Encode([]rune(s))
	if len(u) > tipLen-1 {
		u = u[:tipLen-1]
		if last := u[len(u)-1]; last >= 0xD800 && last <= 0xDBFF { // do not leave half a pair
			u = u[:len(u)-1]
		}
	}
	n := copy(dst[:], u)
	clear(dst[n:])
}

type item struct {
	id    uintptr
	label string
	flags uintptr
}

// menuItems is the context menu: the switch (checked when on) and Exit.
func menuItems(on bool) []item {
	toggle := item{idToggle, "Saltar de equipo", mfString}
	if on {
		toggle.flags |= mfChecked
	}
	return []item{toggle, {0, "", mfSeparator}, {idExit, "Salir", mfString}}
}

// SessionDisables reports whether a WM_WTSSESSION_CHANGE code turns the jump
// off: locking, and the session leaving the screen (user switch, remote).
// Unlocking never turns it on again.
func SessionDisables(code uintptr) bool {
	switch code {
	case wtsSessionLock, wtsConsoleDisconnect, wtsRemoteDisconnect:
		return true
	}
	return false
}
