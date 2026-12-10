package tray

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/txape10/leapedge/internal/config"
	"github.com/txape10/leapedge/internal/edge"
)

func TestTooltip(t *testing.T) {
	for _, c := range []struct {
		on, ready bool
		want      string
	}{
		{true, true, "LeapEdge: activado"},
		{false, true, "LeapEdge: desactivado"},
		{true, false, "LeapEdge: activado · falta configurar"},
		{false, false, "LeapEdge: desactivado · falta configurar"},
	} {
		got := Tooltip(c.on, c.ready)
		if got != c.want {
			t.Errorf("Tooltip(%v, %v) = %q", c.on, c.ready, got)
		}
		if n := len(utf16.Encode([]rune(got))); n >= tipLen {
			t.Errorf("%q ocupa %d", got, n)
		}
	}
}

func TestFillTip(t *testing.T) {
	var dst [tipLen]uint16
	for i := range dst {
		dst[i] = 'x'
	}
	fillTip(&dst, "salto desactivado: ñ")
	if got := utf16ToString(dst[:]); got != "salto desactivado: ñ" {
		t.Fatalf("corto: %q", got)
	}
	if dst[tipLen-1] != 0 {
		t.Fatal("no limpia el resto")
	}

	exact := strings.Repeat("a", tipLen-1)
	fillTip(&dst, exact)
	if utf16ToString(dst[:]) != exact || dst[tipLen-1] != 0 {
		t.Fatal("127 exactos")
	}

	fillTip(&dst, strings.Repeat("b", 200))
	if got := utf16ToString(dst[:]); len(got) != tipLen-1 || dst[tipLen-1] != 0 {
		t.Fatalf("largo: %d, último %d", len(got), dst[tipLen-1])
	}

	// An emoji (two UTF-16 units) across the cut must not leave half of it.
	fillTip(&dst, strings.Repeat("c", tipLen-2)+"😀")
	if got := utf16ToString(dst[:]); got != strings.Repeat("c", tipLen-2) {
		t.Fatalf("par partido: %q", got[len(got)-3:])
	}
	// A whole pair right before the cut stays.
	pair := strings.Repeat("d", tipLen-3) + "😀"
	fillTip(&dst, pair+"más")
	if got := utf16ToString(dst[:]); got != pair {
		t.Fatalf("par entero quitado: %q", got[len(got)-3:])
	}
}

func utf16ToString(u []uint16) string {
	for i, c := range u {
		if c == 0 {
			return string(utf16.Decode(u[:i]))
		}
	}
	return string(utf16.Decode(u))
}

func channels(my, left, right, top, bottom int) config.Channels {
	return config.Channels{My: my, Edges: [edge.NumSides]int{edge.Left: left, edge.Right: right, edge.Top: top, edge.Bottom: bottom}}
}

func TestMenuItems(t *testing.T) {
	for _, on := range []bool{true, false} {
		m := menuItems(on, channels(1, 0, 3, 0, 0))
		if len(m) != 9 || m[0].id != idToggle || m[1].flags != mfSeparator || m[7].flags != mfSeparator ||
			m[8].id != idExit || m[8].label != "Salir" {
			t.Fatalf("menú %v: %+v", on, m)
		}
		if checked := m[0].flags&mfChecked != 0; checked != on {
			t.Errorf("activo=%v pero marcado=%v", on, checked)
		}
	}

	m := menuItems(false, channels(1, 0, 3, 2, 0))
	labels := []string{"Este equipo: canal 1", "Borde izquierdo: ninguno", "Borde derecho: canal 3",
		"Borde superior: canal 2", "Borde inferior: ninguno"}
	for i, want := range labels {
		g := m[2+i]
		if g.label != want || g.flags != mfPopup {
			t.Errorf("grupo %d: %q %#x", i, g.label, g.flags)
		}
	}
	// This computer: channel 1 checked; 2 and 3 are used by edges.
	my := m[2].sub
	if len(my) != 3 || my[0].flags != mfChecked || my[1].flags != mfGrayed || my[2].flags != mfGrayed {
		t.Errorf("este equipo: %+v", my)
	}
	// Right edge: channel 3 checked, channel 1 (this computer) grayed.
	right := m[4].sub
	if len(right) != 4 || right[0].label != "Ninguno" || right[0].flags != 0 || right[1].flags != mfGrayed ||
		right[2].flags != 0 || right[3].flags != mfChecked {
		t.Errorf("borde derecho: %+v", right)
	}

	// Not configured: the edges are grayed until this computer has a channel.
	m = menuItems(false, config.Channels{})
	if m[2].label != "Este equipo: sin configurar" || m[2].flags != mfPopup {
		t.Errorf("sin configurar: %+v", m[2])
	}
	for i := 3; i <= 6; i++ {
		if m[i].flags != mfPopup|mfGrayed {
			t.Errorf("borde %d sin gris: %#x", i, m[i].flags)
		}
	}

	seen := map[uintptr]bool{}
	var walk func([]item)
	walk = func(items []item) {
		for _, it := range items {
			if it.flags&(mfSeparator|mfPopup) == 0 {
				if it.id == 0 || seen[it.id] {
					t.Errorf("id repetido o 0: %d (%s)", it.id, it.label)
				}
				seen[it.id] = true
			}
			walk(it.sub)
		}
	}
	walk(menuItems(true, channels(1, 0, 3, 0, 0)))
	if len(seen) != 2+3+4*4 {
		t.Errorf("%d ids", len(seen))
	}
}

func TestPick(t *testing.T) {
	cur := channels(1, 0, 3, 0, 0)
	if got, ok := pick(idFor(0, 2), cur); !ok || got != channels(2, 0, 3, 0, 0) {
		t.Errorf("este equipo 2: %+v %v", got, ok)
	}
	if got, ok := pick(idFor(int(edge.Right)+1, 0), cur); !ok || got != channels(1, 0, 0, 0, 0) {
		t.Errorf("derecho ninguno: %+v %v", got, ok)
	}
	if got, ok := pick(idFor(int(edge.Bottom)+1, 2), cur); !ok || got != channels(1, 0, 3, 0, 2) {
		t.Errorf("inferior 2: %+v %v", got, ok)
	}
	for _, id := range []uintptr{idToggle, idExit, 0, idFor(0, 1), idFor(0, 0), idFor(0, 4), idFor(5, 1), idFor(1, 4), 99} {
		if got, ok := pick(id, cur); ok || got != cur {
			t.Errorf("id %d aceptado: %+v", id, got)
		}
	}
}

func TestErrorText(t *testing.T) {
	seen := map[string]bool{}
	for _, err := range []error{config.ErrInvalid, config.ErrBusy, config.ErrChanged, config.ErrSave,
		fmt.Errorf("x: %w", config.ErrBusy), errors.New("otro")} {
		seen[ErrorText(err)] = true
	}
	if len(seen) != 5 || !seen["Demasiados cambios seguidos. Espera unos segundos."] {
		t.Errorf("textos: %v", seen)
	}
}

func TestSessionDisables(t *testing.T) {
	for code, want := range map[uintptr]bool{
		0x7: true,  // WTS_SESSION_LOCK
		0x2: true,  // WTS_CONSOLE_DISCONNECT
		0x4: true,  // WTS_REMOTE_DISCONNECT
		0x8: false, // WTS_SESSION_UNLOCK
		0x1: false, // WTS_CONSOLE_CONNECT
		0x5: false, // WTS_SESSION_LOGON
		0:   false,
		99:  false,
	} {
		if got := SessionDisables(code); got != want {
			t.Errorf("código %#x: %v", code, got)
		}
	}
}

func TestPickIcon(t *testing.T) {
	for _, ico := range [][]byte{iconOn, iconOff} {
		for size, want := range map[int]int{16: 16, 20: 20, 17: 20, 30: 32, 64: 64, 100: 64, 1: 16} {
			bits, w, err := pickIcon(ico, size)
			if err != nil || w != want || len(bits) < 40 || int(binary.LittleEndian.Uint32(bits[4:])) != want {
				t.Errorf("tamaño %d: ancho %d, %v", size, w, err)
			}
		}
	}
	bad := [][]byte{nil, {0, 0, 1, 0}, {0, 0, 2, 0, 1, 0}, {0, 0, 1, 0, 0, 0}, iconOn[:30], iconOn[:200]}
	for i, b := range bad {
		if _, _, err := pickIcon(b, 16); err == nil {
			t.Errorf("icono roto %d aceptado", i)
		}
	}
}
