package source

import (
	"bytes"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/txape10/leapedge/internal/config"
	"github.com/txape10/leapedge/internal/edge"
)

func rect(x, y, w, h int) edge.Rect { return edge.Rect{X: x, Y: y, W: w, H: h} }

func ready1(t *testing.T) *Session {
	t.Helper()
	s := &Session{}
	for _, line := range []string{"hello 1", "mon 1 0,0,1920,1080"} {
		if _, _, err := s.Feed([]byte(line)); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
	}
	return s
}

func TestFeedValidMessages(t *testing.T) {
	tests := []struct {
		name  string
		lines []string
		want  Event
	}{
		{"one monitor", []string{"hello 1", "mon 1 0,0,1920,1080"},
			Event{Kind: KindMonitors, Monitors: []edge.Rect{rect(0, 0, 1920, 1080)}}},
		{"two monitors with a negative origin", []string{"hello 1", "mon 2 -1920,0,1920,1080 0,0,2560,1440"},
			Event{Kind: KindMonitors, Monitors: []edge.Rect{rect(-1920, 0, 1920, 1080), rect(0, 0, 2560, 1440)}}},
		{"mon again", []string{"hello 1", "mon 1 0,0,10,10", "mon 1 0,0,20,20"},
			Event{Kind: KindMonitors, Monitors: []edge.Rect{rect(0, 0, 20, 20)}}},
		{"sample", []string{"hello 1", "mon 1 0,0,1920,1080", "p 0 0 0"},
			Event{Kind: KindSample, Sample: edge.Sample{X: 0, Y: 0}}},
		{"sample with buttons", []string{"hello 1", "mon 1 0,0,1920,1080", "p 1919 1079 31"},
			Event{Kind: KindSample, Sample: edge.Sample{X: 1919, Y: 1079, Pressed: true}}},
		{"sample outside every monitor", []string{"hello 1", "mon 1 0,0,1920,1080", "p -1 5 0"},
			Event{Kind: KindLost}},
		{"sample on the far side of the monitor", []string{"hello 1", "mon 1 0,0,1920,1080", "p 1920 5 0"},
			Event{Kind: KindLost}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &Session{}
			var got Event
			var emitted bool
			for _, line := range tt.lines {
				ev, ok, err := s.Feed([]byte(line))
				if err != nil {
					t.Fatalf("%q: %v", line, err)
				}
				got, emitted = ev, ok
			}
			if !emitted || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got (%+v, %v), want %+v", got, emitted, tt.want)
			}
		})
	}
}

func TestHelloEmitsNothing(t *testing.T) {
	if _, ok, err := (&Session{}).Feed([]byte("hello 1")); ok || err != nil {
		t.Errorf("hello: (%v, %v)", ok, err)
	}
}

func TestFeedErrors(t *testing.T) {
	ok := []string{"hello 1", "mon 1 0,0,1920,1080"}
	tests := []struct {
		name  string
		setup []string // valid lines first
		line  string
	}{
		{"empty line", nil, ""},
		{"hello version 3", nil, "hello 3"},
		{"hello without version", nil, "hello"},
		{"hello with extra field", nil, "hello 1 1"},
		{"hello twice", ok[:1], "hello 1"},
		{"hello after mon", ok, "hello 1"},
		{"mon before hello", nil, "mon 1 0,0,10,10"},
		{"p before hello", nil, "p 0 0 0"},
		{"p before mon", ok[:1], "p 0 0 0"},
		{"unknown verb", ok, "key a"},
		{"uppercase verb", nil, "HELLO 1"},
		{"double space", ok, "p  0 0 0"},
		{"leading space", ok, " p 0 0 0"},
		{"trailing space", ok, "p 0 0 0 "},
		{"carriage return", ok, "p 0 0 0\r"},
		{"non-ASCII byte", ok, "p 0 0 \xc3\xa9"},
		{"NUL byte", ok, "p 0 0 0\x00"},
		{"tab separator", ok, "p\t0\t0\t0"},
		{"plus sign", ok, "p +5 0 0"},
		{"leading zero", ok, "p 05 0 0"},
		{"minus zero", ok, "p -0 0 0"},
		{"too big", ok, "p 65536 0 0"},
		{"too small", ok, "p -65536 0 0"},
		{"huge", ok, "p 99999999999999999999 0 0"},
		{"not a number", ok, "p a 0 0"},
		{"hex", ok, "p 0x10 0 0"},
		{"buttons 32", ok, "p 0 0 32"},
		{"buttons negative", ok, "p 0 0 -1"},
		{"p with two fields", ok, "p 0 0"},
		{"p with four fields", ok, "p 0 0 0 0"},
		{"mon 0", ok[:1], "mon 0"},
		{"mon 9", ok[:1], "mon 9 " + strings.TrimSpace(strings.Repeat("0,0,1,1 ", 9))},
		{"mon count mismatch (fewer)", ok[:1], "mon 2 0,0,10,10"},
		{"mon count mismatch (more)", ok[:1], "mon 1 0,0,10,10 0,0,10,10"},
		{"rect with 3 numbers", ok[:1], "mon 1 0,0,10"},
		{"rect with 5 numbers", ok[:1], "mon 1 0,0,10,10,10"},
		{"rect with empty number", ok[:1], "mon 1 0,,10,10"},
		{"zero width", ok[:1], "mon 1 0,0,0,10"},
		{"negative height", ok[:1], "mon 1 0,0,10,-10"},
		{"mon without count", ok[:1], "mon 0,0,10,10"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &Session{}
			for _, l := range tt.setup {
				if _, _, err := s.Feed([]byte(l)); err != nil {
					t.Fatalf("setup %q: %v", l, err)
				}
			}
			ev, emitted, err := s.Feed([]byte(tt.line))
			if !errors.Is(err, ErrProtocol) || emitted || ev.Kind != 0 {
				t.Errorf("got (%+v, %v, %v), want ErrProtocol and no event", ev, emitted, err)
			}
		})
	}
}

func TestErrorsNeverRepeatTheInput(t *testing.T) {
	s := ready1(t)
	_, _, err := s.Feed([]byte("p 123 456 99"))
	if err == nil || strings.ContainsAny(err.Error(), "0123456789") {
		t.Errorf("error %q leaks numbers", err)
	}
}

func TestMonitorsEventDoesNotShareMemory(t *testing.T) {
	s := &Session{}
	s.Feed([]byte("hello 1"))
	ev, _, _ := s.Feed([]byte("mon 1 0,0,100,100"))
	ev.Monitors[0].W = 5
	if _, _, err := s.Feed([]byte("p 50 50 0")); err != nil {
		t.Fatal(err)
	}
	if ev2, _, _ := s.Feed([]byte("p 50 50 0")); ev2.Kind != KindSample {
		t.Errorf("session layout changed through the event: %+v", ev2)
	}
}

func TestEightMonitorsWorstCaseFitsInALine(t *testing.T) {
	line := "mon 8" + strings.Repeat(" -65535,-65535,65535,65535", 8)
	if len(line)+1 > MaxLine {
		t.Fatalf("worst case is %d bytes, over the %d limit", len(line)+1, MaxLine)
	}
	s := &Session{}
	s.Feed([]byte("hello 1"))
	if _, _, err := s.Feed([]byte(line)); err != nil {
		t.Errorf("worst case rejected: %v", err)
	}
}

func TestReadLine(t *testing.T) {
	long := strings.Repeat("a", MaxLine-1) // plus "\n" = exactly MaxLine
	r := NewReader(strings.NewReader("hello 1\n" + long + "\n" + strings.Repeat("b", MaxLine) + "\nlast"))
	for _, want := range []string{"hello 1", long} {
		line, err := ReadLine(r)
		if err != nil || string(line) != want {
			t.Fatalf("got (%q, %v), want %q", line, err, want)
		}
	}
	if _, err := ReadLine(r); !errors.Is(err, ErrProtocol) {
		t.Errorf("line over the limit: %v, want ErrProtocol", err)
	}
}

func TestReadLineEndings(t *testing.T) {
	r := NewReader(strings.NewReader("p 0 0 0\nabc"))
	if line, err := ReadLine(r); err != nil || string(line) != "p 0 0 0" {
		t.Fatalf("got (%q, %v)", line, err)
	}
	if _, err := ReadLine(r); !errors.Is(err, ErrProtocol) {
		t.Errorf("half a line at EOF: %v, want ErrProtocol", err)
	}
	if _, err := ReadLine(NewReader(strings.NewReader(""))); !errors.Is(err, io.EOF) {
		t.Errorf("clean EOF: %v, want io.EOF", err)
	}
}

func FuzzSession(f *testing.F) {
	f.Add("hello 1\nmon 1 0,0,1920,1080\np 5 5 0\n")
	f.Add("hello 1\nmon 2 -1920,0,1920,1080 0,0,2560,1440\np -1 0 31\n")
	f.Add("\x00\xff\n\n  \nmon 99\n")
	f.Fuzz(func(t *testing.T, input string) {
		s := &Session{}
		var monitors []edge.Rect
		for _, line := range strings.Split(input, "\n") {
			ev, ok, err := s.Feed([]byte(line))
			if err != nil {
				if !errors.Is(err, ErrProtocol) || ok {
					t.Fatalf("bad error result: (%v, %v)", ok, err)
				}
				return // the connection would be closed here
			}
			if !ok {
				continue
			}
			switch ev.Kind {
			case KindMonitors:
				if n := len(ev.Monitors); n < 1 || n > MaxMonitors {
					t.Fatalf("%d monitors", n)
				}
				for _, m := range ev.Monitors {
					if m.W < 1 || m.H < 1 || m.X < -MaxCoord || m.X > MaxCoord || m.Y < -MaxCoord || m.Y > MaxCoord {
						t.Fatalf("monitor out of range: %+v", m)
					}
				}
				monitors = ev.Monitors
			case KindSample:
				if !insideAny(monitors, ev.Sample.X, ev.Sample.Y) {
					t.Fatalf("sample outside every monitor: %+v", ev.Sample)
				}
			case KindLost:
			default:
				t.Fatalf("unknown kind %d", ev.Kind)
			}
		}
	})
}

func TestOneLostPerStretchOutsideTheMonitors(t *testing.T) {
	s := ready1(t)
	feed := func(line string) (Event, bool) {
		ev, ok, err := s.Feed([]byte(line))
		if err != nil {
			t.Fatal(err)
		}
		return ev, ok
	}
	if ev, ok := feed("p -1 5 0"); !ok || ev.Kind != KindLost {
		t.Fatalf("first sample outside: (%+v, %v)", ev, ok)
	}
	if _, ok := feed("p -2 5 0"); ok {
		t.Error("a second KindLost for the same stretch")
	}
	if ev, ok := feed("p 5 5 0"); !ok || ev.Kind != KindSample {
		t.Fatalf("back inside: (%+v, %v)", ev, ok)
	}
	if ev, ok := feed("p -1 5 0"); !ok || ev.Kind != KindLost {
		t.Errorf("outside again should report once more: (%+v, %v)", ev, ok)
	}
}

// TestExtensionGolden passes the session written by the GNOME extension
// (gnome-extension/test/protocol_test.js checks protocol.js against the same
// file) through the real parser.
func TestExtensionGolden(t *testing.T) {
	data, err := os.ReadFile("testdata/extension_session.txt")
	if err != nil {
		t.Fatal(err)
	}
	r := NewReader(bytes.NewReader(data))
	s := &Session{}
	var kinds []Kind
	for {
		line, err := ReadLine(r)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		ev, ok, err := s.Feed(line)
		if err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		if ok {
			kinds = append(kinds, ev.Kind)
		}
	}
	want := []Kind{KindMonitors, KindSample, KindSample, KindSample, KindMonitors, KindLost}
	if !reflect.DeepEqual(kinds, want) {
		t.Errorf("events %v, want %v", kinds, want)
	}
}

func session(t *testing.T, lines ...string) (*Session, Event, bool, error) {
	t.Helper()
	s := &Session{}
	var (
		ev  Event
		ok  bool
		err error
	)
	for _, l := range lines {
		if ev, ok, err = s.Feed([]byte(l)); err != nil {
			return s, ev, ok, err
		}
	}
	return s, ev, ok, err
}

func TestVersion2Set(t *testing.T) {
	s, ev, ok, err := session(t, "hello 2", "mon 1 0,0,1920,1080", "set 3 1 0 2 0")
	if err != nil || !ok || ev.Kind != KindSet || s.Version() != 2 {
		t.Fatalf("got (%+v, %v, %v)", ev, ok, err)
	}
	want := config.Channels{My: 3, Edges: [edge.NumSides]int{edge.Left: 1, edge.Top: 2}}
	if ev.Channels != want {
		t.Errorf("channels %+v, want %+v", ev.Channels, want)
	}
	// an edge equal to the own channel is not a protocol error: the program answers err invalid
	if _, ev, ok, err := session(t, "hello 2", "mon 1 0,0,10,10", "set 3 3 0 0 0"); err != nil || !ok || ev.Kind != KindSet {
		t.Errorf("conflicting set: (%+v, %v, %v)", ev, ok, err)
	}
	if s, _, _, err := session(t, "hello 1", "mon 1 0,0,10,10"); err != nil || s.Version() != 1 {
		t.Errorf("version 1 session: %v", err)
	}
}

func TestSetErrors(t *testing.T) {
	for _, tt := range [][]string{
		{"hello 1", "mon 1 0,0,10,10", "set 3 1 0 0 0"}, // version 1 never sets
		{"hello 2", "set 3 1 0 0 0"},                    // before mon
		{"hello 2", "mon 1 0,0,10,10", "set 0 1 0 0 0"}, // own channel 0
		{"hello 2", "mon 1 0,0,10,10", "set 4 1 0 0 0"},
		{"hello 2", "mon 1 0,0,10,10", "set 3 4 0 0 0"},
		{"hello 2", "mon 1 0,0,10,10", "set 3 -1 0 0 0"},
		{"hello 2", "mon 1 0,0,10,10", "set 3 01 0 0 0"},
		{"hello 2", "mon 1 0,0,10,10", "set 3 1 0 0"},
		{"hello 2", "mon 1 0,0,10,10", "set 3 1 0 0 0 0"},
		{"hello 2", "mon 1 0,0,10,10", "set 3 1 0 0 x"},
	} {
		if _, _, _, err := session(t, tt...); !errors.Is(err, ErrProtocol) {
			t.Errorf("%q: error %v, want ErrProtocol", tt, err)
		}
	}
}

func TestFormatConfigAndError(t *testing.T) {
	if got := string(FormatConfig(config.Channels{})); got != "cfg 0 0 0 0 0\n" {
		t.Errorf("empty: %q", got)
	}
	if got := string(FormatConfig(config.Channels{My: 3, Edges: [edge.NumSides]int{edge.Left: 1, edge.Bottom: 2}})); got != "cfg 3 1 0 0 2\n" {
		t.Errorf("config: %q", got)
	}
	for err, want := range map[error]string{
		config.ErrInvalid: "err invalid\n", config.ErrBusy: "err busy\n", config.ErrChanged: "err changed\n",
		config.ErrSave: "err save\n", errors.New("secret /home/user"): "err save\n",
	} {
		if got := string(FormatError(err)); got != want {
			t.Errorf("%v: %q, want %q", err, got, want)
		}
	}
}

// TestGoldenV2 passes the version 2 session written by the extension through
// the parser (gnome-extension/test/protocol_test.js checks protocol.js against
// the same file), and checks the messages of the program against its file.
func TestGoldenV2(t *testing.T) {
	data, err := os.ReadFile("testdata/extension_session_v2.txt")
	if err != nil {
		t.Fatal(err)
	}
	r := NewReader(bytes.NewReader(data))
	s := &Session{}
	var kinds []Kind
	for {
		line, err := ReadLine(r)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		ev, ok, err := s.Feed(line)
		if err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		if ok {
			kinds = append(kinds, ev.Kind)
		}
	}
	want := []Kind{KindMonitors, KindSample, KindSample, KindSet, KindSet, KindMonitors, KindLost}
	if !reflect.DeepEqual(kinds, want) || s.Version() != 2 {
		t.Errorf("events %v (version %d), want %v", kinds, s.Version(), want)
	}

	var got []byte
	got = append(got, FormatConfig(config.Channels{})...)
	got = append(got, FormatConfig(config.Channels{My: 3, Edges: [edge.NumSides]int{edge.Left: 1}})...)
	for _, e := range []error{config.ErrInvalid, config.ErrBusy, config.ErrChanged, config.ErrSave} {
		got = append(got, FormatError(e)...)
	}
	file, err := os.ReadFile("testdata/program_session.txt")
	if err != nil || !bytes.Equal(got, file) {
		t.Errorf("program messages %q, file %q (%v)", got, file, err)
	}
}
