// Package logfile is a log file that rotates itself: past max bytes the file
// becomes path.1 (one copy only) and a new one starts. It is for Windows, where
// the program may have no console; on Linux the service logs to the journal.
//
// It writes what it is given. The callers make sure that this never includes
// pointer coordinates or the Windows device path (which identifies the mouse).
package logfile

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// File is an io.WriteCloser safe for concurrent use.
type File struct {
	mu     sync.Mutex
	path   string
	max    int64
	f      *os.File
	size   int64 // bytes counted since the last rotation (or the opening)
	closed bool
}

// ErrClosed is returned by Write after Close.
var ErrClosed = errors.New("logfile: cerrado")

// Open opens path for appending, creating it and its directory if needed.
// A file already larger than max is rotated on the first Write.
func Open(path string, max int64) (*File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	l := &File{path: path, max: max}
	if err := l.open(); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *File) open() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	l.f, l.size = f, st.Size()
	return nil
}

// Write writes p whole. When p does not fit in what is left of max, the file is
// rotated first; a single p larger than max goes whole into a fresh file.
func (l *File) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return 0, ErrClosed
	}
	if l.f == nil { // a previous reopening failed
		if err := l.open(); err != nil {
			return 0, err
		}
	}
	if l.size > 0 && l.size+int64(len(p)) > l.max {
		if err := l.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}

// rotate closes the file (Windows cannot rename an open one), renames it to
// path.1 and opens a new one. If the rename fails, it goes on appending to the
// same file and counts from zero, so the next try comes after another max
// bytes instead of on every line: nothing is lost, but the file grows past max
// while the problem lasts.
func (l *File) rotate() error {
	l.f.Close() // even on error the handle is gone: go on, a line must not be lost
	l.f = nil
	renamed := os.Rename(l.path, l.path+".1") == nil
	if err := l.open(); err != nil {
		return err
	}
	if !renamed {
		l.size = 0
	}
	return nil
}

// Close closes the file. Calling it again does nothing.
func (l *File) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil
	}
	l.closed = true
	if l.f == nil {
		return nil
	}
	err := l.f.Close()
	l.f = nil
	return err
}
