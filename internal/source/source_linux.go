//go:build linux

package source

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// ErrAlreadyRunning means another LeapEdge holds the lock.
var ErrAlreadyRunning = errors.New("source: another leapedge is already running")

// maxSocketPath is the longest path sockaddr_un holds (108 bytes with the NUL).
const maxSocketPath = 107

// Deps are the outside world. Zero fields take the real implementation.
type Deps struct {
	RuntimeDir       string                     // default $XDG_RUNTIME_DIR
	ShellExe         string                     // default /usr/bin/gnome-shell
	CheckPeer        func(*syscall.Ucred) error // default: same user and ShellExe
	HandshakeTimeout time.Duration              // for hello and the first mon; default 2 s
	MaxLinesPerSec   int                        // default 200
	Now              func() time.Time
}

// Server listens on a Unix socket for the GNOME Shell extension.
type Server struct {
	d    Deps
	path string // socket
	lock *os.File
	ln   *net.UnixListener

	mu      sync.Mutex
	current net.Conn
	closed  bool    // set by Close; nothing new is registered after it
	cfg     []byte  // last "cfg" line published, sent to every new version 2 client
	writer  *writer // of current, only when it speaks version 2

	wg        sync.WaitGroup
	closeOnce sync.Once
}

// Open prepares the socket directory, takes the single-instance lock and
// starts listening. The directory is $XDG_RUNTIME_DIR/leapedge, mode 0700.
// Nothing falls back to /tmp.
func Open(d Deps) (*Server, error) {
	if d.RuntimeDir == "" {
		d.RuntimeDir = os.Getenv("XDG_RUNTIME_DIR")
	}
	if d.ShellExe == "" {
		d.ShellExe = "/usr/bin/gnome-shell"
	}
	if d.CheckPeer == nil {
		exe := d.ShellExe
		d.CheckPeer = func(uc *syscall.Ucred) error { return checkShell(uc, exe) }
	}
	if d.HandshakeTimeout <= 0 {
		d.HandshakeTimeout = 2 * time.Second
	}
	if d.MaxLinesPerSec <= 0 {
		d.MaxLinesPerSec = 200
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.RuntimeDir == "" || !filepath.IsAbs(d.RuntimeDir) {
		return nil, errors.New("source: XDG_RUNTIME_DIR is not set to an absolute path")
	}
	dir := filepath.Join(d.RuntimeDir, "leapedge")
	sock := filepath.Join(dir, "sock")
	if len(sock) > maxSocketPath {
		return nil, fmt.Errorf("source: socket path is %d bytes, over the %d limit", len(sock), maxSocketPath)
	}
	if err := prepareDir(dir); err != nil {
		return nil, err
	}

	lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, fmt.Errorf("source: lock file: %w", err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrAlreadyRunning
		}
		return nil, fmt.Errorf("source: lock: %w", err)
	}

	// Holding the lock, any socket still here belongs to a dead process.
	if fi, err := os.Lstat(sock); err == nil {
		if fi.Mode()&os.ModeSocket == 0 {
			lock.Close()
			return nil, fmt.Errorf("source: %s exists and is not a socket", sock)
		}
		if err := os.Remove(sock); err != nil {
			lock.Close()
			return nil, err
		}
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sock, Net: "unix"})
	if err != nil {
		lock.Close()
		return nil, fmt.Errorf("source: listen: %w", err)
	}
	if err := os.Chmod(sock, 0o600); err != nil {
		ln.Close()
		lock.Close()
		return nil, err
	}
	return &Server{d: d, path: sock, lock: lock, ln: ln}, nil
}

// prepareDir creates dir with mode 0700, or checks that an existing one is a
// real directory, ours, with exactly that mode. It never "fixes" one.
func prepareDir(dir string) error {
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("source: %w", err)
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !fi.IsDir() || !ok || int(st.Uid) != os.Getuid() || fi.Mode().Perm() != 0o700 {
		return fmt.Errorf("source: %s must be a directory of yours with mode 0700", dir)
	}
	return nil
}

// checkShell accepts the same user running ShellExe. This is defence in depth,
// not authentication: a process of the same user can still connect, fork and
// exec gnome-shell in the parent to pass it. The real barrier is the 0700
// directory owned by the user. At worst such a process feeds fake pointer
// samples; no keys or modifiers exist in the protocol. /usr/bin may be replaced
// by an update while the old gnome-shell runs: the kernel then shows the path
// with " (deleted)". Only root can write there.
func checkShell(uc *syscall.Ucred, shellExe string) error {
	if int(uc.Uid) != os.Getuid() {
		return errors.New("different user")
	}
	exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", uc.Pid))
	if err != nil {
		return err
	}
	if !matchesShell(exe, shellExe) {
		return errors.New("not the expected program")
	}
	return nil
}

func matchesShell(exe, shellExe string) bool {
	return exe == shellExe || exe == shellExe+" (deleted)"
}

// Run accepts connections until ctx ends or Close is called, and sends what
// the extension reports to out. It always ends with Close, and returns only
// when every client goroutine has ended. Only the most recent verified client
// is kept: a new one replaces the old. If Run ends because of an error, the
// final KindDisconnected is delivered only if the consumer is still reading out.
func (s *Server) Run(ctx context.Context, out chan<- Event) error {
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		<-ctx.Done()
		s.Close()
	}()
	defer func() { // cancel unblocks sends, Close unblocks reads, then wait
		cancel()
		s.Close()
		s.wg.Wait()
	}()

	for {
		conn, err := s.ln.AcceptUnix()
		if err != nil {
			if errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
				return nil
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() || errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE) {
				time.Sleep(100 * time.Millisecond)
				continue
			}
			return err
		}
		if !s.verified(conn) {
			conn.Close()
			continue
		}
		s.mu.Lock()
		if s.closed { // Close ran while this client was being accepted
			s.mu.Unlock()
			conn.Close()
			return nil
		}
		old := s.current
		s.current = conn
		s.mu.Unlock()
		if old != nil {
			old.Close()
			if !send(ctx, out, Event{Kind: KindDisconnected}) {
				conn.Close()
				return nil
			}
		}
		s.wg.Add(1)
		go s.serve(ctx, conn, out)
	}
}

// verified reads the peer credentials and applies CheckPeer. Nothing is read
// from the connection before this passes.
func (s *Server) verified(conn *net.UnixConn) bool {
	raw, err := conn.SyscallConn()
	if err != nil {
		return false
	}
	var uc *syscall.Ucred
	var credErr error
	if err := raw.Control(func(fd uintptr) {
		uc, credErr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil || credErr != nil || uc == nil {
		return false
	}
	return s.d.CheckPeer(uc) == nil
}

func (s *Server) serve(ctx context.Context, conn net.Conn, out chan<- Event) {
	defer s.wg.Done()
	defer conn.Close()

	r := NewReader(conn)
	var sess Session
	// The network deadline needs the real clock, whatever Deps.Now says.
	if err := conn.SetReadDeadline(time.Now().Add(s.d.HandshakeTimeout)); err != nil {
		s.release(ctx, conn, out)
		return
	}
	handshaken := false
	var w *writer
	windowStart, lines := s.d.Now(), 0

	for {
		line, err := ReadLine(r)
		if err != nil {
			break
		}
		if now := s.d.Now(); now.Sub(windowStart) >= time.Second {
			windowStart, lines = now, 0
		}
		if lines++; lines > s.d.MaxLinesPerSec {
			break
		}
		ev, ok, err := sess.Feed(line)
		if err != nil {
			break
		}
		if sess.Version() == 2 && w == nil {
			if w = s.startWriter(conn); w == nil {
				break
			}
			defer w.stop()
		}
		if ok {
			if !s.isCurrent(conn) { // replaced while this line was already read: drop it
				break
			}
			if !send(ctx, out, ev) {
				break
			}
			if !handshaken && ev.Kind == KindMonitors {
				handshaken = true
				if conn.SetReadDeadline(time.Time{}) != nil {
					break
				}
			}
		}
	}

	s.release(ctx, conn, out)
}

// writer sends the messages of the program to one version 2 client. It lives as
// long as the connection: stop ends it, and a client that does not read (the
// queue is full or a write takes over a second) is disconnected.
type writer struct {
	conn net.Conn
	ch   chan []byte
	done chan struct{}
	once sync.Once
}

func (w *writer) stop() { w.once.Do(func() { close(w.done) }) }

func (w *writer) run(wg *sync.WaitGroup) {
	defer wg.Done()
	for {
		select {
		case <-w.done:
			return
		case line := <-w.ch:
			if w.conn.SetWriteDeadline(time.Now().Add(time.Second)) != nil {
				w.conn.Close()
				return
			}
			if _, err := w.conn.Write(line); err != nil {
				w.conn.Close()
				return
			}
		}
	}
}

// startWriter registers a writer for conn if it is still the current client and
// queues the last published settings. It returns nil if conn is no longer
// current or the server is closing.
func (s *Server) startWriter(conn net.Conn) *writer {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.current != conn {
		return nil
	}
	w := &writer{conn: conn, ch: make(chan []byte, 4), done: make(chan struct{})}
	s.writer = w
	if s.cfg != nil {
		w.ch <- s.cfg
	}
	s.wg.Add(1)
	go w.run(&s.wg)
	return w
}

// Publish remembers line (a "cfg" message) and sends it to the current client if
// it speaks version 2. A version 1 client never receives anything.
func (s *Server) Publish(line []byte) { s.publish(line, true) }

// Reply sends line (for example an "err" message) to the current version 2
// client without remembering it.
func (s *Server) Reply(line []byte) { s.publish(line, false) }

func (s *Server) publish(line []byte, remember bool) {
	line = append([]byte(nil), line...)
	s.mu.Lock()
	defer s.mu.Unlock()
	if remember {
		s.cfg = line
	}
	if w := s.writer; w != nil && w.conn == s.current {
		select {
		case w.ch <- line:
		default:
			w.conn.Close() // the client is not reading
		}
	}
}

func (s *Server) isCurrent(conn net.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current == conn
}

// release tells the consumer the client is gone, unless a newer client already
// replaced this one.
func (s *Server) release(ctx context.Context, conn net.Conn, out chan<- Event) {
	s.mu.Lock()
	still := s.current == conn
	if still {
		s.current = nil
	}
	if s.writer != nil && s.writer.conn == conn {
		s.writer = nil
	}
	s.mu.Unlock()
	if still {
		send(ctx, out, Event{Kind: KindDisconnected})
	}
}

// send delivers ev unless ctx ends first.
func send(ctx context.Context, out chan<- Event, ev Event) bool {
	select {
	case out <- ev:
		return true
	case <-ctx.Done():
		return false
	}
}

// Close stops listening (which removes the socket), closes the client and
// releases the lock. It is safe to call more than once and from any goroutine.
// The lock file stays: removing it would let two instances race.
func (s *Server) Close() error {
	s.mu.Lock()
	s.closed = true
	cur := s.current
	s.mu.Unlock()
	if cur != nil {
		cur.Close()
	}
	s.closeOnce.Do(func() {
		s.ln.Close()
		s.lock.Close()
	})
	return nil
}
