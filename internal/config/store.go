package config

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Errors of Store.Set. None of them carries a path or any received text.
var (
	ErrInvalid = errors.New("config: valores no válidos")
	ErrBusy    = errors.New("config: demasiados cambios seguidos")
	ErrChanged = errors.New("config: el fichero ha cambiado por fuera")
	ErrSave    = errors.New("config: no se pudo guardar")
)

const (
	burst  = 6                // writes allowed at once
	refill = 10 * time.Second // one more write allowed every refill
)

// Store saves channel changes to the settings file.
type Store struct {
	Path string
	Now  func() time.Time // nil means time.Now

	mu     sync.Mutex
	tokens int
	last   time.Time
	init   bool
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Store) take() bool {
	now := s.now()
	if !s.init {
		s.tokens, s.last, s.init = burst, now, true
	}
	if n := int(now.Sub(s.last) / refill); n > 0 {
		s.tokens = min(burst, s.tokens+n)
		s.last = s.last.Add(time.Duration(n) * refill)
	}
	if s.tokens == 0 {
		return false
	}
	s.tokens--
	return true
}

// Set stores want and returns the new settings. cur is what the program is
// using. With ErrChanged the file no longer matches cur (it was edited by hand):
// nothing is written and the returned settings are cur with the channels of the
// file, which the caller should adopt.
func (s *Store) Set(cur Config, want Channels) (Config, error) {
	if want.Validate() != nil {
		return cur, ErrInvalid
	}
	if want == cur.Channels() {
		return cur, nil // nothing to write, and it does not use up the quota
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.take() {
		return cur, ErrBusy
	}
	orig, mode, err := readFile(s.Path)
	if err != nil {
		return cur, ErrSave
	}
	onDisk, err := Parse(bytes.NewReader(orig))
	if err != nil {
		return cur, ErrSave
	}
	if onDisk.Channels() != cur.Channels() {
		return cur.Apply(onDisk.Channels()), ErrChanged
	}
	data, err := Rewrite(orig, want)
	if err != nil {
		return cur, ErrSave
	}
	if err := Save(s.Path, data, mode); err != nil {
		return cur, ErrSave
	}
	return cur.Apply(want), nil
}

// readFile returns the content and permissions of path; a missing file is empty
// and new files are 0600. It refuses links and anything that is not a regular
// file.
func readFile(path string) ([]byte, fs.FileMode, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0o600, nil
	}
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, errors.New("not a regular file")
	}
	if info.Size() > maxFileSize {
		return nil, 0, errors.New("too big")
	}
	data, err := os.ReadFile(path)
	return data, info.Mode().Perm(), err
}

// Save writes data to path atomically (temporary file, sync, rename), keeping
// the permissions in mode. It refuses to replace a link or a non-regular file.
func Save(path string, data []byte, mode fs.FileMode) error {
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return errors.New("config: el destino no es un fichero normal")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".config.txt.tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			tmp.Close()
			os.Remove(name)
		}
	}()
	if err := tmp.Chmod(mode); err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	ok = true
	if d, err := os.Open(dir); err == nil { // make the rename durable
		d.Sync()
		d.Close()
	}
	return nil
}
