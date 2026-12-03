package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"

	"github.com/txape10/leapedge/internal/source"
)

const edgesFor = 60 * time.Second

// runEdges shows, for a minute, which monitor and edge the pointer is on. It
// never talks to the mouse: it is the safe check of scaling, monitors, lock
// screen and UAC before letting the service jump.
func runEdges(stdout, stderr io.Writer) int {
	mode, err := source.SetDPIAwareness()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintln(stdout, "Escalado:", mode)
	session, err := source.CheckSession()
	if err != nil {
		fmt.Fprintln(stderr, "no puedo saber si la sesión está bloqueada:", err)
		return 1
	}
	fmt.Fprintln(stdout, "Sesión:", session)
	fmt.Fprintf(stdout, "Durante %d s digo en qué borde está el cursor. No envío nada al ratón. Ctrl+C para salir antes.\n", int(edgesFor.Seconds()))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, edgesFor)
	defer cancel()

	events := make(chan source.Event, 16)
	done := make(chan struct{})
	go func() {
		defer close(done)
		source.Poll(ctx, source.PollDeps{Cursor: source.CursorPos, Buttons: source.MouseButtonDown, Monitors: source.Monitors}, events)
	}()
	r := &edgeReporter{w: stdout}
	for {
		select {
		case ev := <-events:
			r.handle(ev)
		case <-done:
			for len(events) > 0 { // what Poll sent just before it ended
				r.handle(<-events)
			}
			fmt.Fprintln(stdout, "Fin.")
			return 0
		}
	}
}
