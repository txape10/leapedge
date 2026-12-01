//go:build linux

package source

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/txape10/leapedge/internal/edge"
)

// shortDir returns a short temporary runtime dir: socket paths are limited.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "le")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func allowAll(*syscall.Ucred) error { return nil }

type rig struct {
	srv    *Server
	out    chan Event
	dir    string
	cancel context.CancelFunc
	done   chan error
}

func start(t *testing.T, d Deps) *rig {
	t.Helper()
	if d.RuntimeDir == "" {
		d.RuntimeDir = shortDir(t)
	}
	if d.CheckPeer == nil && d.ShellExe == "" {
		d.CheckPeer = allowAll // tests of the real check set ShellExe
	}
	srv, err := Open(d)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &rig{srv: srv, out: make(chan Event, 64), dir: d.RuntimeDir, cancel: cancel, done: make(chan error, 1)}
	go func() { r.done <- srv.Run(ctx, r.out) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-r.done:
		case <-time.After(3 * time.Second):
			t.Error("Run did not end after cancel")
		}
	})
	return r
}

func (r *rig) dial(t *testing.T) *net.UnixConn {
	t.Helper()
	c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: filepath.Join(r.dir, "leapedge", "sock"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func (r *rig) next(t *testing.T) Event {
	t.Helper()
	select {
	case ev := <-r.out:
		return ev
	case <-time.After(2 * time.Second):
		t.Fatal("no event arrived")
		return Event{}
	}
}

func (r *rig) expectKind(t *testing.T, k Kind) Event {
	t.Helper()
	ev := r.next(t)
	if ev.Kind != k {
		t.Fatalf("event kind %d, want %d", ev.Kind, k)
	}
	return ev
}

func (r *rig) expectNone(t *testing.T) {
	t.Helper()
	select {
	case ev := <-r.out:
		t.Fatalf("unexpected event %+v", ev)
	case <-time.After(100 * time.Millisecond):
	}
}

func write(t *testing.T, c net.Conn, s string) {
	t.Helper()
	if _, err := c.Write([]byte(s)); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// expectClosed waits until the server closes c.
func expectClosed(t *testing.T, c net.Conn) {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 8)
	if _, err := c.Read(buf); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("connection not closed by the server: %v", err)
	}
}

const hello = "hello 1\nmon 1 0,0,1920,1080\n"

func TestEndToEnd(t *testing.T) {
	r := start(t, Deps{})
	c := r.dial(t)
	write(t, c, hello+"p 0 540 0\n")
	ev := r.expectKind(t, KindMonitors)
	if len(ev.Monitors) != 1 || ev.Monitors[0] != (edge.Rect{X: 0, Y: 0, W: 1920, H: 1080}) {
		t.Errorf("monitors %+v", ev.Monitors)
	}
	if s := r.expectKind(t, KindSample); s.Sample != (edge.Sample{X: 0, Y: 540}) {
		t.Errorf("sample %+v", s.Sample)
	}
}

func TestSocketAndDirectoryModes(t *testing.T) {
	r := start(t, Deps{})
	for path, want := range map[string]os.FileMode{
		filepath.Join(r.dir, "leapedge"):         0o700,
		filepath.Join(r.dir, "leapedge", "sock"): 0o600,
		filepath.Join(r.dir, "leapedge", "lock"): 0o600,
	} {
		fi, err := os.Stat(path)
		if err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: %v, %v, want %v", path, fi, err, want)
		}
	}
}

func TestDefaultPeerCheckAcceptsTheExpectedProgram(t *testing.T) {
	exe, err := os.Readlink("/proc/self/exe")
	if err != nil {
		t.Fatal(err)
	}
	r := start(t, Deps{ShellExe: exe}) // no CheckPeer: the default one runs
	write(t, r.dial(t), hello)
	r.expectKind(t, KindMonitors)
}

func TestDefaultPeerCheckRejectsAnotherProgram(t *testing.T) {
	r := start(t, Deps{ShellExe: "/usr/bin/gnome-shell"}) // this test binary is not it
	c := r.dial(t)
	c.Write([]byte(hello)) // may fail: the server closes at once
	expectClosed(t, c)
	r.expectNone(t)
}

func TestCheckShell(t *testing.T) {
	self, err := os.Readlink("/proc/self/exe")
	if err != nil {
		t.Fatal(err)
	}
	me := uint32(os.Getuid())
	tests := []struct {
		name  string
		uc    syscall.Ucred
		exe   string
		allow bool
	}{
		{"same user, expected program", syscall.Ucred{Pid: int32(os.Getpid()), Uid: me}, self, true},
		{"other program", syscall.Ucred{Pid: int32(os.Getpid()), Uid: me}, "/usr/bin/gnome-shell", false},
		{"other user", syscall.Ucred{Pid: int32(os.Getpid()), Uid: me + 1}, self, false},
		{"process that does not exist", syscall.Ucred{Pid: 0x7fffffff, Uid: me}, self, false},
	}
	for _, tt := range tests {
		uc := tt.uc
		if err := checkShell(&uc, tt.exe); (err == nil) != tt.allow {
			t.Errorf("%s: %v, want allowed=%v", tt.name, err, tt.allow)
		}
	}
}

func TestMatchesShell(t *testing.T) {
	for exe, want := range map[string]bool{
		"/usr/bin/gnome-shell":             true,
		"/usr/bin/gnome-shell (deleted)":   true,
		"/usr/bin/gnome-shell-x":           false,
		"/tmp/gnome-shell":                 false,
		"/usr/bin/gnome-shell (deleted) x": false,
		"":                                 false,
	} {
		if got := matchesShell(exe, "/usr/bin/gnome-shell"); got != want {
			t.Errorf("%q: %v, want %v", exe, got, want)
		}
	}
}

func TestForeignClientIsClosedWithoutReadingAnything(t *testing.T) {
	r := start(t, Deps{CheckPeer: func(*syscall.Ucred) error { return errors.New("no") }})
	c := r.dial(t)
	c.Write([]byte(hello + "p 5 5 0\n")) // may fail: the server closes at once
	expectClosed(t, c)
	r.expectNone(t) // a rejected client is never announced
}

func TestProtocolErrorsCloseAndTheNextClientWorks(t *testing.T) {
	for name, bad := range map[string]string{
		"unknown verb": "key a\n",
		"p before mon": "hello 1\np 1 1 0\n",
		"long line":    strings.Repeat("a", MaxLine+10) + "\n",
		"half a line":  "hello 1",
	} {
		t.Run(name, func(t *testing.T) {
			r := start(t, Deps{})
			c := r.dial(t)
			write(t, c, bad)
			if name == "half a line" {
				c.CloseWrite()
			}
			expectClosed(t, c)
			r.expectKind(t, KindDisconnected) // a verified client that breaks the protocol is lost

			c2 := r.dial(t)
			write(t, c2, hello)
			r.expectKind(t, KindMonitors)
		})
	}
}

func TestLostIsReportedAfterAHandshake(t *testing.T) {
	r := start(t, Deps{})
	c := r.dial(t)
	write(t, c, hello+"p 5 5 0\nbad\n")
	r.expectKind(t, KindMonitors)
	r.expectKind(t, KindSample)
	r.expectKind(t, KindDisconnected)
}

func TestDisconnectAndReconnect(t *testing.T) {
	r := start(t, Deps{})
	c := r.dial(t)
	write(t, c, hello)
	r.expectKind(t, KindMonitors)
	c.Close()
	r.expectKind(t, KindDisconnected)
	c2 := r.dial(t)
	write(t, c2, hello)
	r.expectKind(t, KindMonitors)
}

func TestNewClientReplacesTheOld(t *testing.T) {
	r := start(t, Deps{})
	c1 := r.dial(t)
	write(t, c1, hello)
	r.expectKind(t, KindMonitors)
	c2 := r.dial(t)
	write(t, c2, hello)
	expectClosed(t, c1)
	r.expectKind(t, KindDisconnected)
	r.expectKind(t, KindMonitors)
	write(t, c2, "p 5 5 0\n")
	r.expectKind(t, KindSample)
	r.expectNone(t) // the old client's end must not announce a second loss
}

func TestFloodIsCutOff(t *testing.T) {
	r := start(t, Deps{MaxLinesPerSec: 20})
	c := r.dial(t)
	write(t, c, hello)
	r.expectKind(t, KindMonitors)
	write(t, c, strings.Repeat("p 5 5 0\n", 100))
	expectClosed(t, c)
}

func TestSilentClientTimesOut(t *testing.T) {
	r := start(t, Deps{HandshakeTimeout: 400 * time.Millisecond})
	c := r.dial(t)
	write(t, c, "hello 1\n") // hello but never the monitors
	expectClosed(t, c)
	r.expectKind(t, KindDisconnected)
}

func TestIdleClientAfterTheHandshakeIsKept(t *testing.T) {
	r := start(t, Deps{HandshakeTimeout: 400 * time.Millisecond})
	c := r.dial(t)
	write(t, c, hello)
	r.expectKind(t, KindMonitors)
	time.Sleep(700 * time.Millisecond) // pointer at rest: nothing is sent
	write(t, c, "p 5 5 0\n")
	r.expectKind(t, KindSample)
}

func TestStaleSocketIsReplaced(t *testing.T) {
	dir := shortDir(t)
	sockDir := filepath.Join(dir, "leapedge")
	if err := os.Mkdir(sockDir, 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(sockDir, "sock"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	ln.SetUnlinkOnClose(false)
	ln.Close() // leaves the socket file behind, like a crash
	r := start(t, Deps{RuntimeDir: dir})
	write(t, r.dial(t), hello)
	r.expectKind(t, KindMonitors)
}

func TestRegularFileInPlaceOfTheSocketIsNotRemoved(t *testing.T) {
	dir := shortDir(t)
	sockDir := filepath.Join(dir, "leapedge")
	os.Mkdir(sockDir, 0o700)
	file := filepath.Join(sockDir, "sock")
	os.WriteFile(file, []byte("precious"), 0o600)
	if _, err := Open(Deps{RuntimeDir: dir}); err == nil {
		t.Fatal("Open succeeded over a regular file")
	}
	if b, _ := os.ReadFile(file); string(b) != "precious" {
		t.Error("the file was touched")
	}
}

func TestSecondInstanceIsRefused(t *testing.T) {
	r := start(t, Deps{})
	if _, err := Open(Deps{RuntimeDir: r.dir}); !errors.Is(err, ErrAlreadyRunning) {
		t.Errorf("err %v, want ErrAlreadyRunning", err)
	}
}

func TestBadRuntimeDirectories(t *testing.T) {
	t.Run("not set", func(t *testing.T) {
		t.Setenv("XDG_RUNTIME_DIR", "")
		if _, err := Open(Deps{}); err == nil {
			t.Error("accepted")
		}
	})
	t.Run("relative", func(t *testing.T) {
		if _, err := Open(Deps{RuntimeDir: "run/user"}); err == nil {
			t.Error("accepted")
		}
	})
	t.Run("taken from the environment", func(t *testing.T) {
		dir := shortDir(t)
		t.Setenv("XDG_RUNTIME_DIR", dir)
		srv, err := Open(Deps{})
		if err != nil {
			t.Fatal(err)
		}
		srv.Close()
	})
	t.Run("path too long", func(t *testing.T) {
		if _, err := Open(Deps{RuntimeDir: shortDir(t) + "/" + strings.Repeat("d", 100)}); err == nil {
			t.Error("accepted")
		}
	})
	t.Run("directory open to others", func(t *testing.T) {
		dir := shortDir(t)
		os.Mkdir(filepath.Join(dir, "leapedge"), 0o755)
		os.Chmod(filepath.Join(dir, "leapedge"), 0o755)
		if _, err := Open(Deps{RuntimeDir: dir}); err == nil {
			t.Error("accepted")
		}
	})
	t.Run("symlink in place of the directory", func(t *testing.T) {
		dir := shortDir(t)
		target := shortDir(t)
		os.Chmod(target, 0o700)
		os.Symlink(target, filepath.Join(dir, "leapedge"))
		if _, err := Open(Deps{RuntimeDir: dir}); err == nil {
			t.Error("accepted")
		}
	})
}

func TestShutdownRemovesTheSocketAndReleasesTheLock(t *testing.T) {
	dir := shortDir(t)
	r := start(t, Deps{RuntimeDir: dir})
	c := r.dial(t)
	write(t, c, hello)
	r.expectKind(t, KindMonitors)
	r.cancel()
	select {
	case err := <-r.done:
		if err != nil {
			t.Errorf("Run: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not end")
	}
	expectClosed(t, c)
	if _, err := os.Lstat(filepath.Join(dir, "leapedge", "sock")); !os.IsNotExist(err) {
		t.Errorf("socket still there: %v", err)
	}
	srv, err := Open(Deps{RuntimeDir: dir})
	if err != nil {
		t.Fatalf("lock not released: %v", err)
	}
	srv.Close()
	r.done <- nil // let the cleanup read what it expects
}

func TestCloseIsIdempotent(t *testing.T) {
	srv, err := Open(Deps{RuntimeDir: shortDir(t), CheckPeer: allowAll})
	if err != nil {
		t.Fatal(err)
	}
	srv.Close()
	srv.Close()
}

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func TestRateLimitWindowResetsAfterASecond(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	r := start(t, Deps{MaxLinesPerSec: 10, Now: clock.now})
	c := r.dial(t)
	write(t, c, hello) // 2 lines
	r.expectKind(t, KindMonitors)
	write(t, c, strings.Repeat("p 5 5 0\n", 8)) // exactly 10 in the window
	for i := 0; i < 8; i++ {
		r.expectKind(t, KindSample)
	}
	clock.advance(time.Second)
	write(t, c, strings.Repeat("p 5 5 0\n", 10)) // a fresh window: allowed again
	for i := 0; i < 10; i++ {
		r.expectKind(t, KindSample)
	}
	write(t, c, "p 5 5 0\n") // the 11th line of that window
	expectClosed(t, c)
}

func TestCloseDirectlyWhileRunningAndConsumerStopped(t *testing.T) {
	srv, err := Open(Deps{RuntimeDir: shortDir(t), CheckPeer: allowAll})
	if err != nil {
		t.Fatal(err)
	}
	out := make(chan Event) // nobody reads it
	done := make(chan error, 1)
	go func() { done <- srv.Run(context.Background(), out) }()

	c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: srv.path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	write(t, c, hello) // the server now blocks delivering the monitors
	time.Sleep(100 * time.Millisecond)
	srv.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Run: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run hung with a client blocked on a full channel")
	}
}

func TestCloseRacingWithNewConnections(t *testing.T) {
	for i := 0; i < 20; i++ {
		srv, err := Open(Deps{RuntimeDir: shortDir(t), CheckPeer: allowAll})
		if err != nil {
			t.Fatal(err)
		}
		out := make(chan Event, 16)
		done := make(chan error, 1)
		go func() { done <- srv.Run(context.Background(), out) }()
		if c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: srv.path, Net: "unix"}); err == nil {
			defer c.Close()
		}
		srv.Close()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("Run did not end when Close raced with a new client")
		}
	}
}

func readLine(t *testing.T, c net.Conn) string {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	var got []byte
	b := make([]byte, 1)
	for {
		if _, err := c.Read(b); err != nil {
			t.Fatalf("reading a line, got %q: %v", got, err)
		}
		if b[0] == '\n' {
			return string(got)
		}
		got = append(got, b[0])
	}
}

func TestVersion2ClientGetsTheStoredAndLaterConfig(t *testing.T) {
	r := start(t, Deps{})
	r.srv.Publish([]byte("cfg 3 1 0 0 0\n")) // before anybody connects
	c := r.dial(t)
	write(t, c, "hello 2\nmon 1 0,0,1920,1080\n")
	if got := readLine(t, c); got != "cfg 3 1 0 0 0" {
		t.Errorf("first line %q", got)
	}
	r.srv.Publish([]byte("cfg 3 2 0 0 0\n"))
	r.srv.Reply([]byte("err busy\n"))
	if a, b := readLine(t, c), readLine(t, c); a != "cfg 3 2 0 0 0" || b != "err busy" {
		t.Errorf("got %q then %q", a, b)
	}
}

func TestVersion1ClientNeverReceivesAnything(t *testing.T) {
	r := start(t, Deps{})
	c := r.dial(t)
	write(t, c, hello)
	r.expectKind(t, KindMonitors)
	r.srv.Publish([]byte("cfg 3 1 0 0 0\n"))
	r.srv.Reply([]byte("err busy\n"))
	c.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	buf := make([]byte, 16)
	if n, err := c.Read(buf); n != 0 || !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("version 1 client got %q (%v)", buf[:n], err)
	}
}

func TestClientThatDoesNotReadIsDisconnected(t *testing.T) {
	r := start(t, Deps{})
	c := r.dial(t)
	write(t, c, "hello 2\nmon 1 0,0,1920,1080\n")
	r.expectKind(t, KindMonitors)
	big := []byte(strings.Repeat("x", 250) + "\n")
	for i := 0; i < 4000; i++ { // about 1 MB: more than the socket buffer, so a write blocks and times out
		r.srv.Publish(big)
	}
	r.expectKind(t, KindDisconnected)
}
