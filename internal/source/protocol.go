// Package source receives pointer samples from the GNOME Shell extension.
//
// The protocol is plain ASCII, one message per line:
//
// From the extension:
//
//	hello 1|2                     protocol version, first message
//	mon N x,y,w,h x,y,w,h ...     the monitors (1 to MaxMonitors), N rectangles
//	p x y b                       pointer position and button mask (0-31)
//	set M L R T B                 (version 2) channel of this computer (1-3) and
//	                              of the left, right, top and bottom edges (0-3)
//
// From the program, only to a client that said "hello 2" (a version 1 client
// would take any byte as a close):
//
//	cfg M L R T B                 current settings (M is 0 when not configured)
//	err CODE                      a "set" was refused; CODE is invalid, busy,
//	                              changed or save
//
// It carries no keys, no modifiers and nothing else. This file is pure: it
// does not touch the operating system.
package source

import (
	"bufio"
	"bytes"
	"errors"
	"io"

	"github.com/txape10/leapedge/internal/config"
	"github.com/txape10/leapedge/internal/edge"
)

const (
	// MaxLine is the longest message, newline included. Eight monitors with
	// four-digit values take about 140 bytes; the worst case, 214.
	MaxLine     = 256
	MaxMonitors = 8
	MaxCoord    = 65535
	maxButtons  = 31
)

// ErrProtocol means the other end broke the protocol. The connection must be
// closed and the detector disarmed. Errors never contain the offending line or
// any number from it, so nothing about the pointer reaches a log.
var ErrProtocol = errors.New("source: invalid protocol message")

// Kind says what an Event carries.
type Kind uint8

const (
	// KindMonitors carries a new monitor layout.
	KindMonitors Kind = iota + 1
	// KindSample carries a pointer sample inside one of the monitors.
	KindSample
	// KindLost means the pointer is outside every monitor: the detector must be
	// disarmed.
	KindLost
	// KindDisconnected means the extension's connection ended (closed, replaced
	// by a newer one or broke the protocol): disarm too, and nothing more will
	// arrive until it connects again.
	KindDisconnected
	// KindSet asks to change the channel settings (version 2 clients only).
	KindSet
)

// Event is what a valid message turns into.
type Event struct {
	Kind     Kind
	Sample   edge.Sample
	Monitors []edge.Rect
	Channels config.Channels // KindSet
}

// NewReader wraps r so that ReadLine can enforce MaxLine.
func NewReader(r io.Reader) *bufio.Reader { return bufio.NewReaderSize(r, MaxLine) }

// ReadLine returns the next line without its newline. The slice is valid until
// the next read. A line longer than MaxLine, or a connection that ends in the
// middle of a line, gives ErrProtocol; a clean end gives io.EOF. r must come
// from NewReader.
func ReadLine(r *bufio.Reader) ([]byte, error) {
	line, err := r.ReadSlice('\n')
	switch {
	case err == nil:
		return line[:len(line)-1], nil
	case errors.Is(err, bufio.ErrBufferFull):
		return nil, ErrProtocol
	case errors.Is(err, io.EOF) && len(line) > 0:
		return nil, ErrProtocol
	}
	return nil, err
}

type state uint8

const (
	wantHello state = iota
	wantMonitors
	ready
)

// Session checks the order of the messages of one connection.
type Session struct {
	state    state
	version  int // 1 or 2 once "hello" arrived
	monitors []edge.Rect
	lost     bool // KindLost already sent for the current stretch outside the monitors
}

// Version is the protocol version the client announced (0 before "hello").
func (s *Session) Version() int { return s.version }

// FormatConfig is the "cfg" message for ch, with its newline.
func FormatConfig(ch config.Channels) []byte {
	b := []byte("cfg ")
	b = append(b, byte('0'+ch.My))
	for side := edge.Left; side < edge.NumSides; side++ {
		b = append(b, ' ', byte('0'+ch.Edges[side]))
	}
	return append(b, '\n')
}

// FormatError is the "err" message for a refused change. Anything that is not
// one of the known errors of config.Store is reported as "save".
func FormatError(err error) []byte {
	code := "save"
	switch {
	case errors.Is(err, config.ErrInvalid):
		code = "invalid"
	case errors.Is(err, config.ErrBusy):
		code = "busy"
	case errors.Is(err, config.ErrChanged):
		code = "changed"
	}
	return []byte("err " + code + "\n")
}

// Feed handles one line (without its newline). It returns an event when the
// line carries one; "hello" does not. Any error is an ErrProtocol.
func (s *Session) Feed(line []byte) (Event, bool, error) {
	fields, ok := split(line)
	if !ok {
		return Event{}, false, ErrProtocol
	}
	switch string(fields[0]) {
	case "hello":
		if s.state != wantHello || len(fields) != 2 || (string(fields[1]) != "1" && string(fields[1]) != "2") {
			return Event{}, false, ErrProtocol
		}
		s.version = int(fields[1][0] - '0')
		s.state = wantMonitors
		return Event{}, false, nil
	case "mon":
		if s.state == wantHello {
			return Event{}, false, ErrProtocol
		}
		monitors, ok := parseMonitors(fields[1:])
		if !ok {
			return Event{}, false, ErrProtocol
		}
		s.state, s.monitors, s.lost = ready, monitors, false
		return Event{Kind: KindMonitors, Monitors: append([]edge.Rect(nil), monitors...)}, true, nil
	case "set":
		if s.version != 2 || s.state != ready || len(fields) != 6 {
			return Event{}, false, ErrProtocol
		}
		my, ok := parseInt(fields[1], 1, 3)
		if !ok {
			return Event{}, false, ErrProtocol
		}
		ch := config.Channels{My: my}
		for side := edge.Left; side < edge.NumSides; side++ {
			v, ok := parseInt(fields[2+int(side)], 0, 3)
			if !ok {
				return Event{}, false, ErrProtocol
			}
			ch.Edges[side] = v
		}
		return Event{Kind: KindSet, Channels: ch}, true, nil
	case "p":
		if s.state != ready || len(fields) != 4 {
			return Event{}, false, ErrProtocol
		}
		x, okX := parseInt(fields[1], -MaxCoord, MaxCoord)
		y, okY := parseInt(fields[2], -MaxCoord, MaxCoord)
		b, okB := parseInt(fields[3], 0, maxButtons)
		if !okX || !okY || !okB {
			return Event{}, false, ErrProtocol
		}
		if !insideAny(s.monitors, x, y) {
			if s.lost { // one KindLost per stretch outside the monitors
				return Event{}, false, nil
			}
			s.lost = true
			return Event{Kind: KindLost}, true, nil
		}
		s.lost = false
		return Event{Kind: KindSample, Sample: edge.Sample{X: x, Y: y, Pressed: b != 0}}, true, nil
	}
	return Event{}, false, ErrProtocol
}

// split cuts line at single spaces. It refuses anything but printable ASCII,
// and empty fields (leading, trailing or doubled spaces).
func split(line []byte) ([][]byte, bool) {
	if len(line) == 0 || len(line) >= MaxLine {
		return nil, false
	}
	for _, c := range line {
		if c < 0x20 || c > 0x7E {
			return nil, false
		}
	}
	fields := bytes.Split(line, []byte{' '})
	for _, f := range fields {
		if len(f) == 0 {
			return nil, false
		}
	}
	return fields, true
}

func parseMonitors(fields [][]byte) ([]edge.Rect, bool) {
	if len(fields) < 1 {
		return nil, false
	}
	n, ok := parseInt(fields[0], 1, MaxMonitors)
	if !ok || len(fields) != n+1 {
		return nil, false
	}
	monitors := make([]edge.Rect, 0, n)
	for _, f := range fields[1:] {
		parts := bytes.Split(f, []byte{','})
		if len(parts) != 4 {
			return nil, false
		}
		x, okX := parseInt(parts[0], -MaxCoord, MaxCoord)
		y, okY := parseInt(parts[1], -MaxCoord, MaxCoord)
		w, okW := parseInt(parts[2], 1, MaxCoord)
		h, okH := parseInt(parts[3], 1, MaxCoord)
		if !okX || !okY || !okW || !okH {
			return nil, false
		}
		monitors = append(monitors, edge.Rect{X: x, Y: y, W: w, H: h})
	}
	return monitors, true
}

// parseInt reads a decimal integer: an optional "-", digits, no leading zeros
// and no "-0". Atoi would also take "+5" and "007".
func parseInt(b []byte, lo, hi int) (int, bool) {
	neg := len(b) > 0 && b[0] == '-'
	if neg {
		b = b[1:]
	}
	if len(b) == 0 || len(b) > 6 || (b[0] == '0' && (len(b) > 1 || neg)) {
		return 0, false
	}
	n := 0
	for _, c := range b {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	if neg {
		n = -n
	}
	return n, n >= lo && n <= hi
}

func insideAny(monitors []edge.Rect, x, y int) bool {
	for _, m := range monitors {
		if x >= m.X && x < m.X+m.W && y >= m.Y && y < m.Y+m.H {
			return true
		}
	}
	return false
}
