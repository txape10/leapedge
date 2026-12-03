// Package winsys loads Windows system DLLs safely.
package winsys

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

// Package syscall loads only a few DLLs (kernel32 among them) from System32
// alone; any other name would also be searched for in the folder of the .exe.
// Procs therefore loads dll by its absolute path in the system directory, and
// finds every function before use (a missing one would panic in Call).
func Procs(dll string, names ...string) ([]*syscall.LazyProc, error) {
	dir, err := systemDirectory()
	if err != nil {
		return nil, err
	}
	d := syscall.NewLazyDLL(dir + `\` + dll)
	procs := make([]*syscall.LazyProc, len(names))
	for i, n := range names {
		p := d.NewProc(n)
		if err := p.Find(); err != nil {
			return nil, fmt.Errorf("falta %s en %s: %w", n, dll, err)
		}
		procs[i] = p
	}
	return procs, nil
}

func systemDirectory() (string, error) {
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemDirectoryW")
	if err := proc.Find(); err != nil {
		return "", err
	}
	buf := make([]uint16, 260)
	n, _, _ := proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 || int(n) >= len(buf) {
		return "", errors.New("GetSystemDirectoryW failed")
	}
	return syscall.UTF16ToString(buf[:n]), nil
}
