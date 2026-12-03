package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/txape10/leapedge/internal/config"
	"github.com/txape10/leapedge/internal/edge"
	"github.com/txape10/leapedge/internal/source"
)

var sideNames = [edge.NumSides]string{edge.Left: "izquierdo", edge.Right: "derecho", edge.Top: "superior", edge.Bottom: "inferior"}

// edgeReporter turns the events of -bordes into lines for a person. It never
// writes the coordinates of the pointer: only the monitor, the edge and
// whether a button is down, and only when one of them changes.
type edgeReporter struct {
	w        io.Writer
	monitors []edge.Rect
	last     string
}

func (r *edgeReporter) handle(ev source.Event) {
	switch ev.Kind {
	case source.KindMonitors:
		r.monitors, r.last = ev.Monitors, ""
		fmt.Fprintf(r.w, "Pantallas: %d\n", len(ev.Monitors))
		for i, m := range ev.Monitors {
			fmt.Fprintf(r.w, "  pantalla %d: %d x %d, esquina en (%d, %d)\n", i+1, m.W, m.H, m.X, m.Y)
		}
	case source.KindLost:
		r.last = ""
		fmt.Fprintln(r.w, "cursor perdido (fuera de las pantallas, o Windows no lo da: bloqueo, UAC)")
	case source.KindDisconnected:
		r.last = ""
		fmt.Fprintln(r.w, "desactivado")
	case source.KindSample:
		line := r.describe(ev.Sample)
		if line != r.last {
			r.last = line
			fmt.Fprintln(r.w, line)
		}
	}
}

func (r *edgeReporter) describe(s edge.Sample) string {
	screen := 0
	for i, m := range r.monitors {
		if s.X >= m.X && s.X < m.X+m.W && s.Y >= m.Y && s.Y < m.Y+m.H {
			screen = i + 1
			break
		}
	}
	var sides []string
	at := edge.Locate(r.monitors, s.X, s.Y, config.Default().CornerMargin)
	for side := edge.Left; side < edge.NumSides; side++ {
		if at.Has(side) {
			sides = append(sides, sideNames[side])
		}
	}
	name := "ninguno"
	if len(sides) > 0 {
		name = strings.Join(sides, " y ")
	}
	button := "suelto"
	if s.Pressed {
		button = "pulsado"
	}
	return fmt.Sprintf("pantalla %d · borde: %s · botón: %s", screen, name, button)
}
