package logfile

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(b)
}

func open(t *testing.T, path string, max int64) *File {
	t.Helper()
	l, err := Open(path, max)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func write(t *testing.T, l *File, s string) {
	t.Helper()
	if n, err := l.Write([]byte(s)); err != nil || n != len(s) {
		t.Fatalf("Write(%q) = %d, %v", s, n, err)
	}
}

func TestCreatesDirAndFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a", "b", "leapedge.log")
	l := open(t, path, 100)
	write(t, l, "hola\n")
	if got := read(t, path); got != "hola\n" {
		t.Fatalf("contenido %q", got)
	}
	if runtime.GOOS == "windows" {
		return // Go only keeps the read-only bit there
	}
	for p, want := range map[string]os.FileMode{filepath.Dir(path): 0o700, path: 0o600} {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != want {
			t.Errorf("%s: permisos %v, quiero %v", p, st.Mode().Perm(), want)
		}
	}
}

func TestRotatesPastMax(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.log")
	l := open(t, path, 10)
	write(t, l, "12345")
	write(t, l, "67890") // exactly max: no rotation
	if got := read(t, path+".1"); got != "" {
		t.Fatalf("rotó al llegar justo al máximo: %q", got)
	}
	write(t, l, "a") // one byte more
	if got, old := read(t, path), read(t, path+".1"); got != "a" || old != "1234567890" {
		t.Fatalf("actual %q, .1 %q", got, old)
	}
}

func TestSecondRotationReplacesCopy(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.log")
	l := open(t, path, 4)
	write(t, l, "aaaa")
	write(t, l, "bbbb")
	write(t, l, "cccc")
	if got, old := read(t, path), read(t, path+".1"); got != "cccc" || old != "bbbb" {
		t.Fatalf("actual %q, .1 %q", got, old)
	}
	if _, err := os.Stat(path + ".2"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("hay una segunda copia: %v", err)
	}
}

func TestLineLargerThanMax(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.log")
	l := open(t, path, 4)
	write(t, l, "0123456789")
	if got := read(t, path); got != "0123456789" {
		t.Fatalf("contenido %q", got)
	}
	write(t, l, "z")
	if got, old := read(t, path), read(t, path+".1"); got != "z" || old != "0123456789" {
		t.Fatalf("actual %q, .1 %q", got, old)
	}
}

func TestOpenLargeFileRotatesOnFirstWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.log")
	if err := os.WriteFile(path, []byte("viejo-y-grande"), 0o600); err != nil {
		t.Fatal(err)
	}
	l := open(t, path, 5)
	write(t, l, "n")
	if got, old := read(t, path), read(t, path+".1"); got != "n" || old != "viejo-y-grande" {
		t.Fatalf("actual %q, .1 %q", got, old)
	}
}

func TestRenameFailureKeepsWriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.log")
	// A non-empty directory at path.1 makes the rename fail.
	if err := os.MkdirAll(filepath.Join(path+".1", "dentro"), 0o700); err != nil {
		t.Fatal(err)
	}
	l := open(t, path, 10)
	write(t, l, "aaaaaaaa")
	write(t, l, "bbbb") // rotation fails: goes on in the same file, counting from 4
	if err := os.RemoveAll(path + ".1"); err != nil {
		t.Fatal(err)
	}
	write(t, l, "cc") // 4+2 <= 10: no new try yet, although it would work now
	if got := read(t, path); got != "aaaaaaaabbbbcc" {
		t.Fatalf("contenido %q", got)
	}
	if _, err := os.Stat(path + ".1"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("volvió a intentar la rotación antes de tiempo: %v", err)
	}
}

func TestConcurrentWritesDoNotMix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.log")
	l := open(t, path, 2000)
	const workers, lines = 8, 100
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			for i := range lines {
				fmt.Fprintf(l, "w%d línea %03d %s\n", w, i, strings.Repeat("x", 20))
			}
		})
	}
	wg.Wait()
	all := read(t, path+".1") + read(t, path)
	got := strings.Split(strings.TrimSuffix(all, "\n"), "\n")
	// Only the current file and one copy are kept, so older lines are gone;
	// every kept line must be whole.
	if len(got) == 0 {
		t.Fatal("sin líneas")
	}
	for _, line := range got {
		var w, i int
		var rest string
		fmt.Sscanf(line, "w%d línea %d %s", &w, &i, &rest)
		if line != fmt.Sprintf("w%d línea %03d %s", w, i, strings.Repeat("x", 20)) {
			t.Fatalf("línea mezclada: %q", line)
		}
	}
	for _, p := range []string{path, path + ".1"} {
		if b := []byte(read(t, p)); len(b) > 0 && !bytes.HasSuffix(b, []byte("\n")) {
			t.Fatalf("%s no acaba en fin de línea", p)
		}
	}
}

func TestWriteAfterClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.log")
	l, err := Open(path, 10)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatalf("segundo Close: %v", err)
	}
	if _, err := l.Write([]byte("x")); !errors.Is(err, ErrClosed) {
		t.Fatalf("Write tras Close: %v", err)
	}
}
