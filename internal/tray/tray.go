// Package tray is the notification-area icon of leapedgew.exe: an on/off
// switch for the jump and an exit. The texts, the menu and the rule for
// session changes are portable, so they are tested on any system.
package tray

import (
	"errors"
	"fmt"
	"unicode/utf16"

	"github.com/txape10/leapedge/internal/config"
	"github.com/txape10/leapedge/internal/edge"
)

// Values from learn.microsoft.com (WM_WTSSESSION_CHANGE, AppendMenuW).
const (
	wtsConsoleDisconnect = 0x2
	wtsRemoteDisconnect  = 0x4
	wtsSessionLock       = 0x7

	mfString    = 0x0
	mfGrayed    = 0x1
	mfChecked   = 0x8
	mfPopup     = 0x10
	mfSeparator = 0x800
)

// Menu item identifiers (0 means "nothing chosen" for TrackPopupMenu). The
// channel items are idChannels + group*10 + value: group 0 is this computer
// (values 1-3), groups 1-4 are the edges edge.Left..edge.Bottom (values 0-3).
const (
	idToggle   = 1
	idExit     = 2
	idChannels = 100
)

func idFor(group, value int) uintptr { return uintptr(idChannels + group*10 + value) }

const tipLen = 128 // szTip of NOTIFYICONDATAW, in WCHARs, with the final NUL

// Tooltip is the text shown when the pointer rests on the icon. ready is
// whether the channels lead somewhere (config.Config.Ready).
func Tooltip(on, ready bool) string {
	s := "LeapEdge: desactivado"
	if on {
		s = "LeapEdge: activado"
	}
	if !ready {
		s += " · falta configurar"
	}
	return s
}

// Ready is config.Config.Ready for the channels shown in the menu.
func Ready(ch config.Channels) bool {
	return config.Default().Apply(ch).Ready()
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
	sub   []item // with mfPopup
}

var sideNames = [edge.NumSides]string{
	edge.Left: "Borde izquierdo", edge.Right: "Borde derecho", edge.Top: "Borde superior", edge.Bottom: "Borde inferior",
}

// menuItems is the context menu: the switch (checked when on), the channel
// of this computer and where each edge leads, and Exit. The rules are those
// of the GNOME menu: a channel used by an edge cannot be this computer's, and
// no edge can lead to this computer. Without a channel for this computer the
// edges are grayed: it has to be chosen first.
func menuItems(on bool, ch config.Channels) []item {
	toggle := item{id: idToggle, label: "Saltar de equipo"}
	if on {
		toggle.flags |= mfChecked
	}
	items := []item{toggle, {flags: mfSeparator}}

	my := item{label: "Este equipo: sin configurar", flags: mfPopup}
	if ch.My != 0 {
		my.label = fmt.Sprintf("Este equipo: canal %d", ch.My)
	}
	for v := 1; v <= 3; v++ {
		it := item{id: idFor(0, v), label: fmt.Sprintf("Canal %d", v)}
		if v == ch.My {
			it.flags |= mfChecked
		}
		for _, e := range ch.Edges {
			if e == v {
				it.flags |= mfGrayed
			}
		}
		my.sub = append(my.sub, it)
	}
	items = append(items, my)

	for side := edge.Left; side < edge.NumSides; side++ {
		cur := ch.Edges[side]
		g := item{label: sideNames[side] + ": " + channelName(cur, "ninguno", "canal"), flags: mfPopup}
		if ch.My == 0 {
			g.flags |= mfGrayed
		}
		for v := 0; v <= 3; v++ {
			it := item{id: idFor(int(side)+1, v), label: channelName(v, "Ninguno", "Canal")}
			if v == cur {
				it.flags |= mfChecked
			}
			if v != 0 && v == ch.My {
				it.flags |= mfGrayed
			}
			g.sub = append(g.sub, it)
		}
		items = append(items, g)
	}
	return append(items, item{flags: mfSeparator}, item{id: idExit, label: "Salir"})
}

func channelName(v int, none, channel string) string {
	if v == 0 {
		return none
	}
	return fmt.Sprintf("%s %d", channel, v)
}

// pick returns cur changed by the channel item id, and false when id is not
// a channel item or changes nothing.
func pick(id uintptr, cur config.Channels) (config.Channels, bool) {
	if id < idChannels {
		return cur, false
	}
	n := int(id - idChannels)
	group, v := n/10, n%10
	next := cur
	switch {
	case group == 0 && v >= 1 && v <= 3:
		next.My = v
	case group >= 1 && group <= int(edge.NumSides) && v <= 3:
		next.Edges[group-1] = v
	default:
		return cur, false
	}
	return next, next != cur
}

// ErrorText is what the icon says when a change from the menu was not
// applied (the texts of the GNOME menu).
func ErrorText(err error) string {
	switch {
	case errors.Is(err, config.ErrInvalid):
		return "Ese cambio no es válido."
	case errors.Is(err, config.ErrBusy):
		return "Demasiados cambios seguidos. Espera unos segundos."
	case errors.Is(err, config.ErrChanged):
		return "config.txt se ha editado a mano: se usan sus valores."
	case errors.Is(err, config.ErrSave):
		return "No se pudo guardar la configuración."
	}
	return "No se pudo cambiar la configuración."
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
