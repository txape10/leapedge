package tray

import (
	_ "embed"
	"encoding/binary"
	"errors"
)

//go:generate go run ../../tools/mkicon -out .

// The icon when the jump is on (blue) and off (gray), drawn by tools/mkicon
// from assets/icono.
var (
	//go:embed icon_on.ico
	iconOn []byte
	//go:embed icon_off.ico
	iconOff []byte
)

var errBadICO = errors.New("icono no válido")

// pickIcon returns the image of ico for size pixels: that size, else the
// next bigger one, else the biggest. The bits are those of an RT_ICON
// resource, as CreateIconFromResourceEx wants them.
func pickIcon(ico []byte, size int) (bits []byte, width int, err error) {
	le := binary.LittleEndian
	if len(ico) < 6 || le.Uint16(ico[0:]) != 0 || le.Uint16(ico[2:]) != 1 {
		return nil, 0, errBadICO
	}
	n := int(le.Uint16(ico[4:]))
	if n == 0 || len(ico) < 6+16*n {
		return nil, 0, errBadICO
	}
	best := -1
	for i := range n {
		w := int(ico[6+16*i])
		if w == 0 {
			w = 256
		}
		switch {
		case best < 0,
			w >= size && (width < size || w < width),
			width < size && w > width:
			best, width = i, w
		}
	}
	e := ico[6+16*best:]
	length, off := int(le.Uint32(e[8:])), int(le.Uint32(e[12:]))
	if off < 6+16*n || length <= 0 || off > len(ico) || length > len(ico)-off {
		return nil, 0, errBadICO
	}
	return ico[off : off+length], width, nil
}
