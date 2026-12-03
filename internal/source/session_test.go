package source

import (
	"encoding/binary"
	"testing"
)

func sessionBuf(n int, level, flags uint32) []byte {
	b := make([]byte, n)
	if n >= 4 {
		binary.LittleEndian.PutUint32(b, level)
	}
	if n >= sessionInfoMinLen {
		binary.LittleEndian.PutUint32(b[sessionFlagsOffset:], flags)
	}
	return b
}

func TestSessionUnlockedFrom(t *testing.T) {
	for _, c := range []struct {
		name string
		b    []byte
		want bool
	}{
		{"desbloqueada", sessionBuf(232, 1, 1), true},
		{"desbloqueada, justo 20 bytes", sessionBuf(20, 1, 1), true},
		{"bloqueada", sessionBuf(232, 1, 0), false},
		{"desconocido", sessionBuf(232, 1, 0xFFFFFFFF), false},
		{"otro valor", sessionBuf(232, 1, 2), false},
		{"nivel 0", sessionBuf(232, 0, 1), false},
		{"nivel 2", sessionBuf(232, 2, 1), false},
		{"19 bytes", sessionBuf(19, 1, 1), false},
		{"2 bytes", []byte{1, 0}, false},
		{"nil", nil, false},
	} {
		if got := sessionUnlockedFrom(c.b); got != c.want {
			t.Errorf("%s: %v, quiero %v", c.name, got, c.want)
		}
	}
}

func TestDescribeSessionFlags(t *testing.T) {
	for f, want := range map[int32]string{1: "desbloqueada", 0: "bloqueada", -1: "estado desconocido", 7: "estado no previsto (7)"} {
		if got := describeSessionFlags(f); got != want {
			t.Errorf("describeSessionFlags(%d) = %q, quiero %q", f, got, want)
		}
	}
}
