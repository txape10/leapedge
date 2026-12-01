package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/txape10/leapedge/internal/edge"
)

func ch(my, l, r, t, b int) Channels {
	return Channels{My: my, Edges: [edge.NumSides]int{edge.Left: l, edge.Right: r, edge.Top: t, edge.Bottom: b}}
}

func TestRewrite(t *testing.T) {
	tests := []struct {
		name, in string
		want     Channels
		out      string
	}{
		{"keeps comments and timings",
			"# mi config\nmy_channel = 3      # este equipo\nedge.left = 1 # izquierda\ndwell_ms = 400\n\n# fin\n",
			ch(3, 2, 0, 0, 0),
			"# mi config\nmy_channel = 3  # este equipo\nedge.left = 2  # izquierda\ndwell_ms = 400\n\n# fin\n"},
		{"crlf", "my_channel=3\r\nedge.left=1\r\n", ch(2, 1, 0, 0, 0), "my_channel = 2\r\nedge.left = 1\r\n"},
		{"bom", "\xef\xbb\xbfmy_channel = 3\nedge.left = 1\n", ch(3, 1, 0, 0, 0), "\xef\xbb\xbfmy_channel = 3\nedge.left = 1\n"},
		{"missing keys are added", "my_channel = 3\nlog = diagnostic\n", ch(3, 1, 2, 0, 0),
			"my_channel = 3\nlog = diagnostic\nedge.left = 1\nedge.right = 2\n"},
		{"edge to none", "my_channel = 3\nedge.left = 1\nedge.right = 2\n", ch(3, 1, 0, 0, 0),
			"my_channel = 3\nedge.left = 1\nedge.right = none\n"},
		{"no final newline", "my_channel = 3\nedge.left = 1", ch(3, 2, 0, 0, 0), "my_channel = 3\nedge.left = 2\n"},
		{"empty file", "", ch(3, 1, 0, 0, 0), header + "my_channel = 3\nedge.left = 1\n"},
		{"None in any case", "my_channel = 3\nedge.left = None\n", ch(3, 0, 1, 0, 0), "my_channel = 3\nedge.left = none\nedge.right = 1\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Rewrite([]byte(tt.in), tt.want)
			if err != nil || string(got) != tt.out {
				t.Errorf("got (%q, %v)\nwant %q", got, err, tt.out)
			}
		})
	}
}

func TestRewriteRefusesBadInput(t *testing.T) {
	if _, err := Rewrite([]byte("my_channel = 3\n"), ch(3, 3, 0, 0, 0)); err == nil {
		t.Error("edge to own channel accepted")
	}
	if _, err := Rewrite([]byte("color = rojo\n"), ch(3, 1, 0, 0, 0)); err == nil {
		t.Error("file that does not parse was rewritten")
	}
}

func FuzzRewrite(f *testing.F) {
	f.Add("my_channel = 3\nedge.left = 1 # x\n", 3, 1)
	f.Add("\xef\xbb\xbfedge.top = none\r\nmy_channel=1", 2, 3)
	f.Fuzz(func(t *testing.T, in string, my, left int) {
		before, err := Parse(strings.NewReader(in))
		if err != nil {
			return
		}
		want := ch(my%4, left%4, 0, 0, 0)
		out, err := Rewrite([]byte(in), want)
		if err != nil {
			return
		}
		after, err := Parse(strings.NewReader(string(out)))
		if err != nil || after != before.Apply(want) {
			t.Fatalf("rewrite changed more than asked: %q -> %q", in, out)
		}
	})
}

func TestSaveKeepsModeAndRefusesLinks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "config.txt")
	if err := Save(path, []byte("a\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o640 {
		t.Errorf("mode %v, want 0640", info.Mode().Perm())
	}
	if d, _ := os.Stat(filepath.Dir(path)); d.Mode().Perm() != 0o700 {
		t.Errorf("directory mode %v, want 0700", d.Mode().Perm())
	}
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if err := Save(link, []byte("b\n"), 0o600); err == nil {
		t.Error("a symbolic link was replaced")
	}
	if b, _ := os.ReadFile(path); string(b) != "a\n" {
		t.Errorf("target changed through the link: %q", b)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("stray files left: %v", entries)
	}
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newStore(t *testing.T, content string) (*Store, *clock, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.txt")
	if content != "" {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c := &clock{t: time.Unix(1000, 0)}
	return &Store{Path: path, Now: c.now}, c, path
}

func TestStoreSetWritesAndKeepsTheRest(t *testing.T) {
	s, _, path := newStore(t, "my_channel = 3 # yo\nedge.left = 1\ndwell_ms = 400\n")
	cur, _ := Parse(strings.NewReader("my_channel = 3\nedge.left = 1\ndwell_ms = 400\n"))
	got, err := s.Set(cur, ch(3, 2, 0, 0, 0))
	if err != nil || got.Edges[edge.Left] != 2 || got.Dwell != cur.Dwell {
		t.Fatalf("got (%+v, %v)", got, err)
	}
	b, _ := os.ReadFile(path)
	if string(b) != "my_channel = 3  # yo\nedge.left = 2\ndwell_ms = 400\n" {
		t.Errorf("file: %q", b)
	}
}

func TestStoreSetCreatesAMissingFile(t *testing.T) {
	s, _, path := newStore(t, "")
	got, err := s.Set(Default(), ch(3, 1, 0, 0, 0))
	if err != nil || !got.Ready() {
		t.Fatalf("got (%+v, %v)", got, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Error(err)
	}
}

func TestStoreSetNoChangeDoesNotWriteOrUseQuota(t *testing.T) {
	s, _, path := newStore(t, "my_channel = 3\nedge.left = 1\n")
	cur, _ := Parse(strings.NewReader("my_channel = 3\nedge.left = 1\n"))
	for i := 0; i < 20; i++ {
		if _, err := s.Set(cur, ch(3, 1, 0, 0, 0)); err != nil {
			t.Fatal(err)
		}
	}
	os.Remove(path)
	if _, err := s.Set(cur, ch(3, 1, 0, 0, 0)); err != nil {
		t.Error("an unchanged request touched the file")
	}
}

func TestStoreSetErrors(t *testing.T) {
	s, _, _ := newStore(t, "my_channel = 3\nedge.left = 1\n")
	cur, _ := Parse(strings.NewReader("my_channel = 3\nedge.left = 1\n"))
	if _, err := s.Set(cur, ch(3, 3, 0, 0, 0)); err != ErrInvalid {
		t.Errorf("invalid: %v", err)
	}
	// edited by hand: the file says left = 2 while the program uses 1
	s2, _, path2 := newStore(t, "my_channel = 3\nedge.left = 2\n")
	got, err := s2.Set(cur, ch(3, 1, 1, 0, 0))
	if err != ErrChanged || got.Edges[edge.Left] != 2 {
		t.Errorf("changed: got (%+v, %v)", got, err)
	}
	if b, _ := os.ReadFile(path2); string(b) != "my_channel = 3\nedge.left = 2\n" {
		t.Errorf("file written despite the change: %q", b)
	}
	// broken file
	s3, _, _ := newStore(t, "color = rojo\n")
	if _, err := s3.Set(cur, ch(3, 2, 0, 0, 0)); err != ErrSave {
		t.Errorf("broken file: %v", err)
	}
}

func TestStoreSetQuota(t *testing.T) {
	s, c, _ := newStore(t, "my_channel = 3\nedge.left = 1\n")
	cur, _ := Parse(strings.NewReader("my_channel = 3\nedge.left = 1\n"))
	for i := 0; i < burst; i++ {
		next := ch(3, 2, 0, 0, 0) // alternates 2, 1, 2, 1...: every request really changes the file
		if i%2 == 1 {
			next = ch(3, 1, 0, 0, 0)
		}
		var err error
		if cur, err = s.Set(cur, next); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
	}
	// burst is even, so cur is back to left = 1: ask for 2
	if _, err := s.Set(cur, ch(3, 2, 0, 0, 0)); err != ErrBusy {
		t.Fatalf("after the burst: %v, want ErrBusy", err)
	}
	c.t = c.t.Add(refill)
	if _, err := s.Set(cur, ch(3, 2, 0, 0, 0)); err != nil {
		t.Errorf("after one refill: %v", err)
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	if c, err := Load(filepath.Join(dir, "missing.txt")); err != nil || c.Ready() || c.Dwell != Default().Dwell {
		t.Errorf("missing file: got (%+v, %v), want the defaults", c, err)
	}
	path := filepath.Join(dir, "config.txt")
	os.WriteFile(path, []byte("my_channel = 3\nedge.left = 1\n"), 0o600)
	if c, err := Load(path); err != nil || !c.Ready() {
		t.Errorf("good file: got (%+v, %v)", c, err)
	}
	link := filepath.Join(dir, "link.txt")
	os.Symlink(path, link)
	if c, err := Load(link); err != nil || !c.Ready() {
		t.Errorf("a link to a good file: got (%+v, %v)", c, err)
	}
	os.WriteFile(path, []byte("color = rojo\n"), 0o600)
	if _, err := Load(path); err == nil {
		t.Error("a broken file was accepted")
	}
}
