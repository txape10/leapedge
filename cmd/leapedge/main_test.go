package main

import (
	"bytes"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/txape10/leapedge/internal/hid"
	"github.com/txape10/leapedge/internal/hidpp"
)

func TestPickDevice(t *testing.T) {
	mouse := hid.DeviceInfo{Path: "/dev/hidraw2", Name: "mouse", HIDPP: true}
	other := hid.DeviceInfo{Path: "/dev/hidraw5", Name: "other", HIDPP: true}
	kbd := hid.DeviceInfo{Path: "/dev/hidraw0", Name: "kbd"}
	broken := hid.DeviceInfo{Path: "/dev/hidraw7", Err: errors.New("boom")}

	tests := []struct {
		name    string
		devs    []hid.DeviceInfo
		path    string
		want    string // path, or "" when an error is expected
		errPart string
	}{
		{"single device", []hid.DeviceInfo{kbd, mouse}, "", "/dev/hidraw2", ""},
		{"none", []hid.DeviceInfo{kbd}, "", "", "ningún dispositivo"},
		{"several need a choice", []hid.DeviceInfo{mouse, other}, "", "", "elige uno"},
		{"choice resolves several", []hid.DeviceInfo{mouse, other}, "/dev/hidraw5", "/dev/hidraw5", ""},
		{"path of a keyboard is refused", []hid.DeviceInfo{kbd, mouse}, "/dev/hidraw0", "", "no es un dispositivo Logitech"},
		{"unknown path is refused", []hid.DeviceInfo{mouse}, "/dev/hidraw9", "", "no es un dispositivo Logitech"},
		{"broken node asked for by path", []hid.DeviceInfo{broken, mouse}, "/dev/hidraw7", "", "no se pudo leer: boom"},
		{"broken node is mentioned when nothing else is found", []hid.DeviceInfo{broken}, "", "", "boom"},
		{"broken node is skipped", []hid.DeviceInfo{broken, mouse}, "", "/dev/hidraw2", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := pickDevice(tt.devs, tt.path)
			if tt.errPart != "" {
				if err == nil || !strings.Contains(err.Error(), tt.errPart) {
					t.Fatalf("error %v, want it to contain %q", err, tt.errPart)
				}
				return
			}
			if err != nil || got.Path != tt.want {
				t.Errorf("got (%q, %v), want %q", got.Path, err, tt.want)
			}
		})
	}
}

// fakeMouse answers the GetFeature request with feature index 0x0A and records
// everything written to it.
type fakeMouse struct {
	mu        sync.Mutex
	writes    [][]byte
	reply     []byte
	silent    bool  // never answers GetFeature
	failWrite int   // the Nth write (1-based) fails, 0 = none
	writeErr  error // error for that write
}

func (m *fakeMouse) Write(r []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writes = append(m.writes, append([]byte(nil), r...))
	if m.failWrite != 0 && len(m.writes) == m.failWrite {
		return m.writeErr
	}
	if !m.silent && r[2] == 0x00 { // ROOT call: answer with index 0x0A
		m.reply = append([]byte{hidpp.ReportLong, hidpp.DeviceDirect, 0x00, hidpp.SoftwareIDFeature, 0x0A}, make([]byte, 15)...)
	}
	return nil
}

func (m *fakeMouse) Read(buf []byte, _ time.Duration) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.reply == nil {
		return 0, nil
	}
	n := copy(buf, m.reply)
	m.reply = nil
	return n, nil
}

func (m *fakeMouse) Close() error { return nil }

// setup installs a fake mouse and fails the test if anything is opened when
// forbidOpen is set. It returns the mouse and a counter of openHID calls.
func setup(t *testing.T, mouse *fakeMouse) *int {
	t.Helper()
	opened := new(int)
	enumerate = func() ([]hid.DeviceInfo, error) {
		return []hid.DeviceInfo{{Path: "/dev/hidraw2", Name: "mouse", HIDPP: true}}, nil
	}
	openHID = func(string) (hid.Transport, error) { *opened++; return mouse, nil }
	t.Cleanup(func() { enumerate, openHID = hid.Enumerate, hid.Open })
	return opened
}

func runWith(stdin string, args ...string) (code int, out, errOut string) {
	var o, e bytes.Buffer
	code = run(args, strings.NewReader(stdin), &o, &e)
	return code, o.String(), e.String()
}

func TestDiagnosticOnlyAsksForTheFeatureIndex(t *testing.T) {
	mouse := &fakeMouse{}
	setup(t, mouse)
	code, out, errOut := runWith("", "-diagnostico")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, "índice 0x0A") {
		t.Errorf("output %q does not show the index", out)
	}
	want := hidpp.BuildGetFeature(hidpp.DeviceDirect, hidpp.FeatureChangeHost)
	if len(mouse.writes) != 1 || !bytes.Equal(mouse.writes[0], want) {
		t.Errorf("writes %x, want exactly one %x", mouse.writes, want)
	}
}

func literal(t *testing.T, prefix string) []byte {
	t.Helper()
	b, err := hex.DecodeString(prefix)
	if err != nil {
		t.Fatal(err)
	}
	return append(b, make([]byte, hidpp.LongLength-len(b))...)
}

func TestChannelSendsExactlyTheExpectedBytes(t *testing.T) {
	for channel, host := range map[string]string{"1": "00", "2": "01", "3": "02"} {
		t.Run("canal "+channel, func(t *testing.T) {
			mouse := &fakeMouse{}
			setup(t, mouse)
			code, out, errOut := runWith("si\n", "-canal", channel)
			if code != 0 {
				t.Fatalf("exit %d: %s", code, errOut)
			}
			if !strings.Contains(out, "Orden enviada al canal "+channel) {
				t.Errorf("output %q", out)
			}
			if len(mouse.writes) != 2 {
				t.Fatalf("%d writes, want 2", len(mouse.writes))
			}
			if want := literal(t, "11ff000a1814"); !bytes.Equal(mouse.writes[0], want) {
				t.Errorf("first write %x, want %x", mouse.writes[0], want)
			}
			if want := literal(t, "11ff0a1b"+host); !bytes.Equal(mouse.writes[1], want) {
				t.Errorf("second write %x, want %x", mouse.writes[1], want)
			}
		})
	}
}

func TestBadUsageTouchesNothing(t *testing.T) {
	enumerate = func() ([]hid.DeviceInfo, error) { t.Fatal("enumerated"); return nil, nil }
	openHID = func(string) (hid.Transport, error) { t.Fatal("opened"); return nil, nil }
	t.Cleanup(func() { enumerate, openHID = hid.Enumerate, hid.Open })
	for _, args := range [][]string{
		{}, {"-canal", "0"}, {"-canal", "4"}, {"-canal", "-1"},
		{"-canal", "1", "-diagnostico"}, {"-canal", "256"}, {"-canal", "257"}, {"-canal", "99999999999"}, {"-canal", "1", "2"}, {"-dispositivo", "/dev/hidraw2"}, {"-nope"},
	} {
		if code, _, _ := runWith("si\n", args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
}

func TestChannelNeedsAnExplicitYes(t *testing.T) {
	for _, answer := range []string{"no\n", "", "s\n", "sí\n", "\n"} {
		mouse := &fakeMouse{}
		opened := setup(t, mouse)
		if code, _, _ := runWith(answer, "-canal", "1"); code != 1 {
			t.Errorf("answer %q: exit %d, want 1", answer, code)
		}
		if *opened != 0 || len(mouse.writes) != 0 {
			t.Errorf("answer %q: opened %d times, %d writes, want nothing", answer, *opened, len(mouse.writes))
		}
	}
	// accepted spellings
	for _, answer := range []string{"si\n", "SI\n", "  Si  \n", "si"} {
		setup(t, &fakeMouse{})
		if code, _, errOut := runWith(answer, "-canal", "1"); code != 0 {
			t.Errorf("answer %q: exit %d: %s", answer, code, errOut)
		}
	}
}

func TestChannelFailedSendIsReportedAndNotRetried(t *testing.T) {
	mouse := &fakeMouse{failWrite: 2, writeErr: errors.New("boom")}
	setup(t, mouse)
	code, _, errOut := runWith("si\n", "-canal", "1")
	if code != 1 || !strings.Contains(errOut, "no se pudo enviar la orden") || !strings.Contains(errOut, "boom") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
	if len(mouse.writes) != 2 {
		t.Errorf("%d writes, want 2 (no retry)", len(mouse.writes))
	}
}

func TestChannelWithoutAnswerToGetFeatureSendsNoSwitch(t *testing.T) {
	mouse := &fakeMouse{silent: true}
	setup(t, mouse)
	if code, _, _ := runWith("si\n", "-canal", "1"); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if len(mouse.writes) == 0 {
		t.Error("GetFeature was never attempted")
	}
	for _, w := range mouse.writes {
		if !bytes.Equal(w, hidpp.BuildGetFeature(hidpp.DeviceDirect, hidpp.FeatureChangeHost)) {
			t.Errorf("wrote %x, only GetFeature is allowed without an index", w)
		}
	}
}

type countingReader struct{ reads int }

func (r *countingReader) Read([]byte) (int, error) { r.reads++; return 0, io.EOF }

func TestDiagnosticDoesNotReadStdin(t *testing.T) {
	setup(t, &fakeMouse{})
	stdin := &countingReader{}
	var o, e bytes.Buffer
	if code := run([]string{"-diagnostico"}, stdin, &o, &e); code != 0 {
		t.Errorf("exit %d: %s", code, e.String())
	}
	if stdin.reads != 0 {
		t.Errorf("stdin was read %d times", stdin.reads)
	}
}

func TestChannelRefusesAReadErrorAsAnAnswer(t *testing.T) {
	mouse := &fakeMouse{}
	setup(t, mouse)
	var o, e bytes.Buffer
	if code := run([]string{"-canal", "1"}, iotest.ErrReader(errors.New("broken")), &o, &e); code != 1 || len(mouse.writes) != 0 {
		t.Errorf("exit %d with %d writes, want 1 and none", code, len(mouse.writes))
	}
}

func (m *fakeMouse) snapshot() [][]byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([][]byte(nil), m.writes...)
}

func TestEdgesFlagIsExclusive(t *testing.T) {
	opened := setup(t, &fakeMouse{})
	for _, args := range [][]string{
		{"-bordes", "-diagnostico"}, {"-bordes", "-canal", "1"}, {"-bordes", "-servicio"},
		{"-bordes", "-dispositivo", "x"}, {"-bordes", "-config", "x.txt"},
	} {
		if code, _, _ := runWith("", args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
	if *opened != 0 {
		t.Error("a device was opened")
	}
}
