package source

import (
	"encoding/binary"
	"fmt"
)

// What WTSQuerySessionInformationW returns for WTSSessionInfoEx: a WTSINFOEXW
// whose Level is 1 and whose Data holds a WTSINFOEX_LEVEL1_W. Only Level and
// SessionFlags are read; sessionstructs.go checks the offsets.
const (
	sessionLevelOffset = 0
	sessionFlagsOffset = 16
	sessionInfoMinLen  = sessionFlagsOffset + 4

	// WTS_SESSIONSTATE_LOCK and WTS_SESSIONSTATE_UNLOCK. Windows 7 and Server
	// 2008 R2 swap them (a defect documented by Microsoft); LeapEdge needs
	// Windows 10 or later.
	wtsSessionStateLock   = 0
	wtsSessionStateUnlock = 1
)

// sessionFlags reads SessionFlags from the buffer, checking its length and
// level first.
func sessionFlags(b []byte) (int32, error) {
	if len(b) < sessionInfoMinLen {
		return 0, fmt.Errorf("respuesta de %d bytes, demasiado corta", len(b))
	}
	if lv := binary.LittleEndian.Uint32(b[sessionLevelOffset:]); lv != 1 {
		return 0, fmt.Errorf("respuesta de nivel %d, espero 1", lv)
	}
	return int32(binary.LittleEndian.Uint32(b[sessionFlagsOffset:])), nil
}

// sessionUnlockedFrom reports whether the buffer clearly says "unlocked". A
// locked or unknown state, or any odd buffer, counts as locked.
func sessionUnlockedFrom(b []byte) bool {
	f, err := sessionFlags(b)
	return err == nil && f == wtsSessionStateUnlock
}

func describeSessionFlags(f int32) string {
	switch f {
	case wtsSessionStateUnlock:
		return "desbloqueada"
	case wtsSessionStateLock:
		return "bloqueada"
	case -1:
		return "estado desconocido"
	}
	return fmt.Sprintf("estado no previsto (%d)", f)
}
