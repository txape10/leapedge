package tray

import (
	"strings"
	"testing"
	"unicode/utf16"
)

func TestTooltip(t *testing.T) {
	on, off := Tooltip(true), Tooltip(false)
	if on == off || !strings.Contains(on, "activado") || !strings.Contains(off, "desactivado") {
		t.Fatalf("textos: %q / %q", on, off)
	}
	for _, s := range []string{on, off} {
		if n := len(utf16.Encode([]rune(s))); n >= tipLen {
			t.Errorf("%q ocupa %d", s, n)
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

func TestMenuItems(t *testing.T) {
	for _, on := range []bool{true, false} {
		m := menuItems(on)
		if len(m) != 3 || m[0].id != idToggle || m[1].flags != mfSeparator || m[2].id != idExit || m[2].label != "Salir" {
			t.Fatalf("menú %v: %+v", on, m)
		}
		if checked := m[0].flags&mfChecked != 0; checked != on {
			t.Errorf("activo=%v pero marcado=%v", on, checked)
		}
	}
	if idToggle == idExit || idToggle == 0 || idExit == 0 {
		t.Fatal("ids")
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
