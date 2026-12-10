package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/txape10/leapedge/internal/config"
	"github.com/txape10/leapedge/internal/edge"
	"github.com/txape10/leapedge/internal/hid"
)

func TestParamsOf(t *testing.T) {
	c := config.Default()
	c.MyChannel = 1
	c.Edges[edge.Right] = 3
	c.Dwell, c.Cooldown, c.CornerMargin, c.Log = 420*time.Millisecond, time.Second, 25, "diagnostic"
	p := paramsOf(c)
	if p.Detector.Dwell != c.Dwell || p.Detector.Cooldown != c.Cooldown || p.Detector.Margin != 25 ||
		p.Detector.Mapped != c.Mapped() || p.Channels != c.Edges || !p.Diagnostic {
		t.Fatalf("paramsOf = %+v", p)
	}
	c.Log = "normal"
	if paramsOf(c).Diagnostic {
		t.Fatal("diagnóstico con log = normal")
	}
}

func TestLoadServiceConfig(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "no-existe.txt")
	var errOut bytes.Buffer
	cfg, path, ok := loadServiceConfig(missing, &errOut)
	if !ok || path != missing || cfg.Ready() {
		t.Fatalf("fichero que falta: ok=%v ruta=%q listo=%v (%s)", ok, path, cfg.Ready(), errOut.String())
	}

	key := filepath.Join(dir, "key.txt")
	if err := os.WriteFile(key, []byte("my_channel = 1\nedge.right = 3\ntrigger = key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	if _, _, ok := loadServiceConfig(key, &errOut); ok || !strings.Contains(errOut.String(), "trigger = key") {
		t.Fatalf("trigger = key aceptado: %q", errOut.String())
	}

	good := filepath.Join(dir, "bien.txt")
	if err := os.WriteFile(good, []byte("my_channel = 1\nedge.right = 3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg, _, ok := loadServiceConfig(good, &errOut); !ok || !cfg.Ready() || cfg.Edges[edge.Right] != 3 {
		t.Fatalf("configuración buena: ok=%v %+v", ok, cfg)
	}
}

func TestPickQuietNeverShowsPaths(t *testing.T) {
	const secret = `\\?\hid#identificador-del-raton`
	mouse := hid.DeviceInfo{Path: secret + "1", Name: "046D:B034", HIDPP: true}
	other := hid.DeviceInfo{Path: secret + "2", Name: "046D:B035", HIDPP: true}
	broken := hid.DeviceInfo{Path: secret + "3", Err: errors.New("acceso denegado")}
	plainDev := hid.DeviceInfo{Path: secret + "4", Name: "1234:5678"}

	if d, err := pickQuiet([]hid.DeviceInfo{plainDev, mouse, broken}); err != nil || d.Path != mouse.Path {
		t.Fatalf("un ratón: %+v, %v", d, err)
	}
	for name, devs := range map[string][]hid.DeviceInfo{
		"ninguno":          {plainDev},
		"ninguno y rotos":  {plainDev, broken},
		"varios":           {mouse, other},
		"varios y un roto": {mouse, broken, other},
	} {
		_, err := pickQuiet(devs)
		if err == nil {
			t.Fatalf("%s: sin error", name)
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("%s: el error lleva la ruta: %v", name, err)
		}
	}
	if _, err := pickQuiet([]hid.DeviceInfo{mouse, other}); !strings.Contains(err.Error(), "046D:B034") {
		t.Errorf("varios: no dice cuáles: %v", err)
	}
}

func TestChannelApplier(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "leapedge", "config.txt")
	cfg := config.Default()
	apply := channelApplier(&config.Store{Path: path}, &cfg)

	want := config.Channels{My: 1}
	want.Edges[edge.Right] = 3
	p, got, err := apply(want)
	if err != nil || got != want || cfg.Channels() != want || !cfg.Ready() || p.Channels != want.Edges {
		t.Fatalf("sin fichero: %v %+v %+v", err, got, cfg.Channels())
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "edge.right = 3") || !strings.HasPrefix(string(data), "# LeapEdge") {
		t.Fatalf("fichero creado: %q %v", data, err)
	}

	bad := want
	bad.Edges[edge.Left] = 1 // the channel of this computer
	if _, got, err := apply(bad); !errors.Is(err, config.ErrInvalid) || got != want || cfg.Channels() != want {
		t.Fatalf("no válido: %v %+v", err, got)
	}
}
