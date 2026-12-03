package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/txape10/leapedge/internal/edge"
	"github.com/txape10/leapedge/internal/source"
)

func TestEdgeReporter(t *testing.T) {
	var out bytes.Buffer
	r := &edgeReporter{w: &out}
	laptop := edge.Rect{X: 0, Y: 0, W: 1920, H: 1080}
	external := edge.Rect{X: 1920, Y: 0, W: 2560, H: 1440}
	r.handle(source.Event{Kind: source.KindMonitors, Monitors: []edge.Rect{laptop, external}})
	samples := []edge.Sample{
		{X: 4479, Y: 700},                // right edge of the desktop
		{X: 4479, Y: 701},                // same edge: no new line
		{X: 4479, Y: 700, Pressed: true}, // button down
		{X: 1919, Y: 500},                // seam between the screens
		{X: 4479, Y: 10},                 // corner
		{X: 0, Y: 500},                   // left edge of the laptop
	}
	for _, s := range samples {
		r.handle(source.Event{Kind: source.KindSample, Sample: s})
	}
	r.handle(source.Event{Kind: source.KindLost})
	want := []string{
		"Pantallas: 2",
		"  pantalla 1: 1920 x 1080, esquina en (0, 0)",
		"  pantalla 2: 2560 x 1440, esquina en (1920, 0)",
		"pantalla 2 · borde: derecho · botón: suelto",
		"pantalla 2 · borde: derecho · botón: pulsado",
		"pantalla 1 · borde: ninguno · botón: suelto",
		"pantalla 2 · borde: ninguno · botón: suelto",
		"pantalla 1 · borde: izquierdo · botón: suelto",
		"cursor perdido (fuera de las pantallas, o Windows no lo da: bloqueo, UAC)",
	}
	got := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, n := range []string{"4479", "701", "500"} {
		if strings.Contains(out.String(), n) {
			t.Errorf("a coordinate of the pointer (%s) was written", n)
		}
	}
}
