package source

import (
	"errors"
	"fmt"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/txape10/leapedge/internal/winsys"
)

var (
	wtsOnce sync.Once
	wtsErr  error

	procWTSQuerySessionInformation, procWTSFreeMemory *syscall.LazyProc
)

func loadWTS() error {
	wtsOnce.Do(func() {
		var p []*syscall.LazyProc
		p, wtsErr = winsys.Procs("wtsapi32.dll", "WTSQuerySessionInformationW", "WTSFreeMemory")
		if wtsErr == nil {
			procWTSQuerySessionInformation, procWTSFreeMemory = p[0], p[1]
		}
	})
	return wtsErr
}

const (
	wtsCurrentServerHandle = 0          // WTS_CURRENT_SERVER_HANDLE, (HANDLE)NULL
	wtsCurrentSession      = ^uint32(0) // WTS_CURRENT_SESSION, (DWORD)-1
	wtsSessionInfoEx       = 25         // WTSSessionInfoEx in WTS_INFO_CLASS
)

// querySessionFlags asks Windows for the SessionFlags of this session.
func querySessionFlags() (int32, error) {
	var buf *byte
	var n uint32
	r, _, err := procWTSQuerySessionInformation.Call(wtsCurrentServerHandle, uintptr(wtsCurrentSession),
		wtsSessionInfoEx, uintptr(unsafe.Pointer(&buf)), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		if err == syscall.Errno(0) {
			return 0, errors.New("WTSQuerySessionInformationW falló sin código de error")
		}
		return 0, fmt.Errorf("WTSQuerySessionInformationW: %w", err)
	}
	if buf == nil {
		return 0, errors.New("WTSQuerySessionInformationW no devolvió datos")
	}
	defer procWTSFreeMemory.Call(uintptr(unsafe.Pointer(buf)))
	return sessionFlags(unsafe.Slice(buf, n))
}

// sessionUnlocked reports whether Windows clearly says that this session is
// unlocked. Any failure counts as locked.
func sessionUnlocked() bool {
	if loadWTS() != nil {
		return false
	}
	f, err := querySessionFlags()
	return err == nil && f == wtsSessionStateUnlock
}

// CheckSession makes sure the lock state can be read, so that a failure is
// reported instead of a pointer silently lost all the time. It returns the
// state read and the mean time of one query.
func CheckSession() (string, error) {
	if err := loadWTS(); err != nil {
		return "", err
	}
	const tries = 10
	var f int32
	start := time.Now()
	for range tries {
		var err error
		if f, err = querySessionFlags(); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%s (cada consulta tarda %v)", describeSessionFlags(f), time.Since(start)/tries), nil
}
