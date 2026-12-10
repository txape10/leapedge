package main

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"os"
	"testing"
)

func TestDraw(t *testing.T) {
	const size = 32 // one pixel per SVG unit
	px := draw(size, colorOn)
	at := func(x, y int) color.NRGBA { return px[y*size+x] }

	if p := at(16, 16); p.A != 255 || p.R != colorOn.R || p.G != colorOn.G || p.B != colorOn.B {
		t.Errorf("centro del ratón: %+v", p)
	}
	for _, c := range [][2]int{{0, 0}, {31, 31}, {7, 12}, {25, 12}} { // corners, screen
		if a := at(c[0], c[1]).A; a != 0 {
			t.Errorf("(%d,%d) debería ser transparente: alfa %d", c[0], c[1], a)
		}
	}
	// The button gap (x 15.35-16.65) falls across pixels 15 and 16: both
	// mostly transparent, inside an opaque mouse.
	if a, b, below := at(15, 7).A, at(16, 7).A, at(15, 14).A; a >= 128 || b >= 128 || below != 255 {
		t.Errorf("hueco de los botones: %d %d, debajo %d", a, b, below)
	}
	if a := at(2, 12).A; a != 255 { // left side of the monitor, x 0.7-3.3
		t.Errorf("borde del monitor: alfa %d", a)
	}
	partial := false
	for _, p := range draw(16, colorOn) {
		if p.A > 0 && p.A < 255 {
			partial = true
		}
	}
	if !partial {
		t.Error("sin suavizado a 16 px")
	}
}

func TestEncodeICO(t *testing.T) {
	ico := encodeICO(colorOff)
	if !bytes.Equal(ico, encodeICO(colorOff)) {
		t.Fatal("no es determinista")
	}
	le := binary.LittleEndian
	if le.Uint16(ico[0:]) != 0 || le.Uint16(ico[2:]) != 1 || int(le.Uint16(ico[4:])) != len(sizes) {
		t.Fatalf("cabecera: % x", ico[:6])
	}
	end := 6 + 16*len(sizes)
	for i, s := range sizes {
		e := ico[6+16*i:]
		n, off := int(le.Uint32(e[8:])), int(le.Uint32(e[12:]))
		if int(e[0]) != s || int(e[1]) != s || le.Uint16(e[4:]) != 1 || le.Uint16(e[6:]) != 32 || off != end {
			t.Fatalf("entrada %d: % x", s, e[:16])
		}
		dib := ico[off : off+n]
		if le.Uint32(dib[0:]) != 40 || int(le.Uint32(dib[4:])) != s || int(le.Uint32(dib[8:])) != 2*s || le.Uint16(dib[14:]) != 32 {
			t.Fatalf("DIB %d: % x", s, dib[:16])
		}
		if want := 40 + s*s*4 + (s+31)/32*4*s; n != want {
			t.Fatalf("tamaño %d: %d, debería ser %d", s, n, want)
		}
		end += n
	}
	if end != len(ico) {
		t.Fatalf("sobran o faltan bytes: %d de %d", end, len(ico))
	}
}

// The .ico files in internal/tray must be what the generator makes now.
func TestCommittedIconsUpToDate(t *testing.T) {
	for name, c := range map[string]color.RGBA{"icon_on.ico": colorOn, "icon_off.ico": colorOff} {
		got, err := os.ReadFile("../../internal/tray/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, encodeICO(c)) {
			t.Errorf("%s no está al día: go generate ./internal/tray", name)
		}
	}
}
