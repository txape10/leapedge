//go:build amd64 || arm64

package source

import (
	"testing"
	"unsafe"
)

func TestSessionOffsets(t *testing.T) {
	var s wtsInfoExW
	if got := unsafe.Offsetof(s.Level); got != sessionLevelOffset {
		t.Errorf("Level en %d, quiero %d", got, sessionLevelOffset)
	}
	if got := unsafe.Offsetof(s.Data) + unsafe.Offsetof(s.Data.SessionFlags); got != sessionFlagsOffset {
		t.Errorf("SessionFlags en %d, quiero %d", got, sessionFlagsOffset)
	}
}
