package main

import (
	"bytes"
	"encoding/binary"
	"image/color"
)

// Sizes in the .ico: the small icon of the notification area at 100-400 %
// scaling and a few more. 256 is left out: it would need PNG inside the .ico.
var sizes = []int{16, 20, 24, 28, 32, 40, 48, 64}

// encodeICO writes an icon file (ICONDIR, ICONDIRENTRY per image, then the
// images) with one 32-bit DIB per size: BITMAPINFOHEADER with biHeight twice
// the height, the BGRA rows bottom-up, then the 1-bit AND mask (1 where fully
// transparent), rows padded to 32 bits.
func encodeICO(c color.RGBA) []byte {
	var images [][]byte
	for _, s := range sizes {
		images = append(images, encodeDIB(s, draw(s, c)))
	}
	var b bytes.Buffer
	le := binary.LittleEndian
	w16 := func(v uint16) { b.Write(le.AppendUint16(nil, v)) }
	w32 := func(v uint32) { b.Write(le.AppendUint32(nil, v)) }

	w16(0) // idReserved
	w16(1) // idType: icon
	w16(uint16(len(sizes)))
	offset := 6 + 16*len(sizes)
	for i, s := range sizes {
		b.WriteByte(byte(s)) // bWidth
		b.WriteByte(byte(s)) // bHeight
		b.WriteByte(0)       // bColorCount
		b.WriteByte(0)       // bReserved
		w16(1)               // wPlanes
		w16(32)              // wBitCount
		w32(uint32(len(images[i])))
		w32(uint32(offset))
		offset += len(images[i])
	}
	for _, img := range images {
		b.Write(img)
	}
	return b.Bytes()
}

func encodeDIB(size int, px []color.NRGBA) []byte {
	le := binary.LittleEndian
	maskRow := (size + 31) / 32 * 4
	b := make([]byte, 0, 40+size*size*4+maskRow*size)
	b = le.AppendUint32(b, 40)             // biSize
	b = le.AppendUint32(b, uint32(size))   // biWidth
	b = le.AppendUint32(b, uint32(2*size)) // biHeight: XOR + AND
	b = le.AppendUint16(b, 1)              // biPlanes
	b = le.AppendUint16(b, 32)             // biBitCount
	b = le.AppendUint32(b, 0)              // biCompression: BI_RGB
	b = le.AppendUint32(b, uint32(size*size*4))
	b = append(b, make([]byte, 16)...) // pels per metre, colours used/important
	for y := size - 1; y >= 0; y-- {
		for x := range size {
			p := px[y*size+x]
			b = append(b, p.B, p.G, p.R, p.A)
		}
	}
	for y := size - 1; y >= 0; y-- {
		row := make([]byte, maskRow)
		for x := range size {
			if px[y*size+x].A == 0 {
				row[x/8] |= 0x80 >> (x % 8)
			}
		}
		b = append(b, row...)
	}
	return b
}
