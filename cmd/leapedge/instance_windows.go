package main

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"github.com/txape10/leapedge/internal/winsys"
)

// instanceName is the mutex that keeps one LeapEdge per session; the tray
// version uses the same one, so the console and the tray exclude each other.
const instanceName = `Local\LeapEdge`

var errAlreadyRunning = errors.New("LeapEdge ya está en marcha en esta sesión")

// singleInstance takes the session mutex. It returns errAlreadyRunning when
// another LeapEdge holds it. Windows closes the handle when the process ends;
// release does it before.
func singleInstance() (release func(), err error) {
	p, err := winsys.Procs("kernel32.dll", "CreateMutexW", "CloseHandle")
	if err != nil {
		return nil, err
	}
	createMutex, closeHandle := p[0], p[1]
	name, err := syscall.UTF16PtrFromString(instanceName)
	if err != nil {
		return nil, err
	}
	// The handle is valid also when the mutex existed; then the last error is
	// ERROR_ALREADY_EXISTS (learn.microsoft.com, CreateMutexW).
	h, _, callErr := createMutex.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		if callErr == syscall.ERROR_ACCESS_DENIED {
			// Probably held by a LeapEdge running as administrator (not verified).
			return nil, fmt.Errorf("%w (probablemente como administrador)", errAlreadyRunning)
		}
		return nil, fmt.Errorf("CreateMutexW: %w", callErr)
	}
	if callErr == syscall.ERROR_ALREADY_EXISTS {
		closeHandle.Call(h)
		return nil, errAlreadyRunning
	}
	return func() { closeHandle.Call(h) }, nil
}
