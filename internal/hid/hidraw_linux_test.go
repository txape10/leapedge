//go:build linux

package hid

import (
	"bytes"
	"errors"
	"os"
	"sync"
	"syscall"
	"testing"
	"time"
)

// pair returns a transport and the other end of a packet socket, which keeps
// message boundaries like hidraw does.
func pair(t *testing.T) (Transport, *os.File) {
	t.Helper()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_SEQPACKET|syscall.SOCK_NONBLOCK|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	a, b := os.NewFile(uintptr(fds[0]), "a"), os.NewFile(uintptr(fds[1]), "b")
	tr, err := newFileTransport(a)
	if err != nil {
		t.Fatalf("socket end is not pollable: %v", err)
	}
	t.Cleanup(func() { tr.Close(); b.Close() })
	return tr, b
}

func send(t *testing.T, peer *os.File, data []byte) {
	t.Helper()
	if _, err := peer.Write(data); err != nil {
		t.Fatalf("peer write: %v", err)
	}
}

func TestReadReturnsOneReportPerCall(t *testing.T) {
	tr, peer := pair(t)
	first, second := bytes.Repeat([]byte{0x11}, 20), bytes.Repeat([]byte{0x22}, 20)
	send(t, peer, first)
	send(t, peer, second)
	buf := make([]byte, 64)
	for _, want := range [][]byte{first, second} {
		n, err := tr.Read(buf, time.Second)
		if err != nil || !bytes.Equal(buf[:n], want) {
			t.Fatalf("got (%x, %v), want %x", buf[:n], err, want)
		}
	}
}

func TestReadTimesOutWithZeroAndNoError(t *testing.T) {
	tr, _ := pair(t)
	start := time.Now()
	n, err := tr.Read(make([]byte, 64), 50*time.Millisecond)
	if n != 0 || err != nil {
		t.Fatalf("got (%d, %v), want (0, nil)", n, err)
	}
	if d := time.Since(start); d < 40*time.Millisecond || d > 2*time.Second {
		t.Errorf("returned after %v, want about 50ms", d)
	}
}

func TestReadWithNothingToDoDoesNotBlock(t *testing.T) {
	tr, _ := pair(t)
	if n, err := tr.Read(nil, time.Second); n != 0 || err == nil {
		t.Errorf("empty buffer: got (%d, %v), want an error", n, err)
	}
	if n, err := tr.Read(make([]byte, 8), 0); n != 0 || err != nil {
		t.Errorf("zero timeout: got (%d, %v)", n, err)
	}
}

func TestReadAfterPeerClosedIsAnError(t *testing.T) {
	tr, peer := pair(t)
	peer.Close()
	n, err := tr.Read(make([]byte, 64), time.Second)
	if err == nil || n != 0 {
		t.Errorf("got (%d, %v), want an error", n, err)
	}
}

func TestCloseUnblocksARunningRead(t *testing.T) {
	tr, _ := pair(t)
	done := make(chan error, 1)
	go func() {
		_, err := tr.Read(make([]byte, 64), 30*time.Second)
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	tr.Close()
	select {
	case err := <-done:
		if !errors.Is(err, os.ErrClosed) {
			t.Errorf("Read returned %v after Close, want ErrClosed", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Read still blocked 2s after Close")
	}
}

func TestWriteSendsTheWholeReport(t *testing.T) {
	tr, peer := pair(t)
	report := bytes.Repeat([]byte{0x33}, 20)
	if err := tr.Write(report); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, 64)
	n, err := peer.Read(got)
	if err != nil || !bytes.Equal(got[:n], report) {
		t.Errorf("peer got (%x, %v), want %x", got[:n], err, report)
	}
	if err := tr.Write(nil); err == nil {
		t.Error("empty write accepted")
	}
}

func TestConcurrentReadAndWrite(t *testing.T) {
	tr, peer := pair(t)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			if err := tr.Write([]byte{0x11, byte(i)}); err != nil {
				t.Errorf("write: %v", err)
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		buf := make([]byte, 64)
		for i := 0; i < 50; i++ {
			send(t, peer, []byte{0x11, byte(i)})
			if n, err := tr.Read(buf, time.Second); err != nil || n != 2 {
				t.Errorf("read: (%d, %v)", n, err)
				return
			}
		}
	}()
	wg.Wait()
}

func TestOpenRejectsMissingAndRegularFiles(t *testing.T) {
	if _, err := Open(t.TempDir() + "/nope"); err == nil {
		t.Error("missing file accepted")
	}
	f := t.TempDir() + "/plain"
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(f); err == nil {
		t.Error("regular file accepted")
	}
}

func TestOpenReportsPermissionErrors(t *testing.T) {
	// /dev/mem is a character device root-only on a normal system.
	if os.Geteuid() == 0 {
		t.Skip("running as root")
	}
	tr, err := Open("/dev/mem")
	if tr != nil {
		tr.Close()
		t.Skip("this user can open /dev/mem")
	}
	if !errors.Is(err, os.ErrPermission) && !errors.Is(err, os.ErrNotExist) {
		t.Errorf("error %v, want permission or not-exist", err)
	}
}

func TestNewFileTransportRejectsFilesWithoutDeadlines(t *testing.T) {
	f, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := newFileTransport(f); err == nil {
		t.Error("a file without deadline support was accepted")
	}
}
