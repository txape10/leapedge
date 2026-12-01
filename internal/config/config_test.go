package config

import (
	"strings"
	"testing"
	"time"

	"github.com/txape10/leapedge/internal/edge"
)

func TestParseUbuntuExample(t *testing.T) {
	c, err := Parse(strings.NewReader(`
# Ubuntu, Windows on the left
my_channel = 3
edge.left = 1      # to the Windows laptop
edge.right = none
`))
	if err != nil {
		t.Fatal(err)
	}
	if c.MyChannel != 3 || c.Edges[edge.Left] != 1 || c.Edges[edge.Right] != 0 {
		t.Errorf("unexpected values: %+v", c)
	}
	if c.Mapped() != edge.Left.Bit() {
		t.Errorf("Mapped() = %04b", c.Mapped())
	}
	if c.Trigger != "dwell" || c.Dwell != 350*time.Millisecond || c.Cooldown != 1500*time.Millisecond ||
		c.CornerMargin != 40 || c.Log != "normal" || c.Key != "ctrl" {
		t.Errorf("defaults wrong: %+v", c)
	}
}

func TestParseAllKeys(t *testing.T) {
	c, err := Parse(strings.NewReader(`
my_channel = 1
edge.left = none
edge.right = 3
edge.top = 2
edge.bottom = NONE
trigger = KEY
dwell_ms = 500
key = Shift
cooldown_ms = 2000
corner_margin_px = 0
log = diagnostic
`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Edges != [edge.NumSides]int{0, 3, 2, 0} || c.Trigger != "key" || c.Dwell != 500*time.Millisecond ||
		c.Key != "shift" || c.Cooldown != 2*time.Second || c.CornerMargin != 0 || c.Log != "diagnostic" {
		t.Errorf("unexpected values: %+v", c)
	}
}

func TestParseErrors(t *testing.T) {
	const ok = "my_channel = 1\nedge.right = 3\n"
	tests := []struct {
		name, in, want string
	}{
		{"edge without my_channel", "edge.left = 1\n", "falta my_channel"},
		{"edge to own channel", "my_channel = 1\nedge.left = 1\n", "edge.left lleva al canal 1"},
		{"unknown key", ok + "color = rojo\n", "línea 3: clave desconocida"},
		{"line without equals", ok + "hola\n", "línea 3: se esperaba"},
		{"empty value", ok + "log =\n", "línea 3: se esperaba"},
		{"empty key", ok + "= 4\n", "línea 3: se esperaba"},
		{"repeated key", ok + "my_channel = 2\n", "línea 3: la clave \"my_channel\" está repetida"},
		{"channel 0", "my_channel = 0\nedge.right = 3\n", "línea 1: my_channel debe ser"},
		{"channel 4", "my_channel = 1\nedge.right = 4\n", "línea 2: edge.right debe ser"},
		{"channel text", "my_channel = uno\nedge.right = 3\n", "línea 1: my_channel debe ser un número"},
		{"utf-16 file", "m\x00y\x00", "UTF-16"},
		{"uppercase key", "My_Channel = 1\n", "minúsculas"},
		{"dwell too small", ok + "dwell_ms = 149\n", "dwell_ms"},
		{"dwell too large", ok + "dwell_ms = 2001\n", "dwell_ms"},
		{"cooldown too small", ok + "cooldown_ms = 299\n", "cooldown_ms"},
		{"margin too large", ok + "corner_margin_px = 501\n", "corner_margin_px"},
		{"margin negative", ok + "corner_margin_px = -1\n", "corner_margin_px"},
		{"bad trigger", ok + "trigger = push\n", "trigger debe ser"},
		{"bad key", ok + "key = tab\n", "key debe ser"},
		{"bad log", ok + "log = verbose\n", "log debe ser"},
		{"too big", strings.Repeat("# x\n", 20000), "supera"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(strings.NewReader(tt.in))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestParseToleratesWindowsLineEndingsAndSpacing(t *testing.T) {
	c, err := Parse(strings.NewReader("my_channel=1\r\n  edge.right   =   3  \r\n"))
	if err != nil || c.MyChannel != 1 || c.Edges[edge.Right] != 3 {
		t.Errorf("got (%+v, %v)", c, err)
	}
}

func TestParseSkipsAUTF8ByteOrderMark(t *testing.T) {
	c, err := Parse(strings.NewReader("\xef\xbb\xbfmy_channel = 1\nedge.right = 3\n"))
	if err != nil || c.MyChannel != 1 {
		t.Errorf("got (%+v, %v)", c, err)
	}
}

func FuzzParse(f *testing.F) {
	f.Add("my_channel = 3\nedge.left = 1\n")
	f.Add("= = =\n#\n\x00")
	f.Fuzz(func(t *testing.T, in string) {
		c, err := Parse(strings.NewReader(in))
		if err != nil {
			return
		}
		if c.Mapped() == 0 || c.MyChannel < 1 || c.MyChannel > 3 {
			t.Errorf("accepted an unusable config: %q", in)
		}
		for side := edge.Left; side < edge.NumSides; side++ {
			if ch := c.Edges[side]; ch < 0 || ch > 3 || ch == c.MyChannel {
				t.Errorf("edge %v leads to channel %d (my_channel %d): %q", side, ch, c.MyChannel, in)
			}
		}
		if c.Dwell < 150*time.Millisecond || c.Dwell > 2*time.Second || c.Cooldown < 300*time.Millisecond ||
			c.Cooldown > 10*time.Second || c.CornerMargin < 0 || c.CornerMargin > 500 {
			t.Errorf("value out of range accepted: %q", in)
		}
	})
}

func TestParseNotConfiguredIsNotAnError(t *testing.T) {
	for _, in := range []string{"", "# solo comentarios\n", "my_channel = 1\n", "my_channel = 1\nedge.left = none\n"} {
		c, err := Parse(strings.NewReader(in))
		if err != nil || c.Ready() {
			t.Errorf("%q: got (ready=%v, %v), want a valid but not ready config", in, c.Ready(), err)
		}
	}
	if c, err := Parse(strings.NewReader("my_channel = 3\nedge.left = 1\n")); err != nil || !c.Ready() {
		t.Errorf("configured file: got (ready=%v, %v)", c.Ready(), err)
	}
}

func TestChannelsValidate(t *testing.T) {
	ok := Channels{My: 3, Edges: [edge.NumSides]int{1, 0, 2, 0}}
	if err := ok.Validate(); err != nil {
		t.Errorf("valid channels rejected: %v", err)
	}
	bad := []Channels{
		{My: 0}, {My: 4},
		{My: 3, Edges: [edge.NumSides]int{3, 0, 0, 0}},
		{My: 3, Edges: [edge.NumSides]int{0, 4, 0, 0}},
		{My: 3, Edges: [edge.NumSides]int{0, 0, -1, 0}},
	}
	for _, ch := range bad {
		if ch.Validate() == nil {
			t.Errorf("%+v accepted", ch)
		}
	}
}
