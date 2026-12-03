//go:build amd64 || arm64

package source

import "unsafe"

// Memory layout of WTSINFOEXW with a WTSINFOEX_LEVEL1_W inside (field order and
// types from learn.microsoft.com, lengths from wtsapi32.h). Only the tests use
// it, to check sessionLevelOffset and sessionFlagsOffset on any 64-bit system.
type wtsInfoExLevel1W struct {
	SessionID      uint32
	SessionState   uint32
	SessionFlags   int32
	WinStationName [32 + 1]uint16
	UserName       [20 + 1]uint16
	DomainName     [17 + 1]uint16
	Times          [5]int64 // LogonTime ... CurrentTime (LARGE_INTEGER)
	Counters       [6]uint32
}

type wtsInfoExW struct {
	Level uint32
	Data  wtsInfoExLevel1W // the union WTSINFOEX_LEVEL_W has only this member
}

var (
	_ [232 - unsafe.Sizeof(wtsInfoExW{})]byte
	_ [unsafe.Sizeof(wtsInfoExW{}) - 232]byte
)
