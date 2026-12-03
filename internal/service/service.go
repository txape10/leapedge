// Package service is the loop that turns pointer events into channel switches.
// It owns the edge Detector, which is not safe for concurrent use.
package service

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/txape10/leapedge/internal/config"
	"github.com/txape10/leapedge/internal/edge"
	"github.com/txape10/leapedge/internal/source"
)

// Params is what the loop needs from the configuration.
type Params struct {
	Detector   edge.Params
	Channels   [edge.NumSides]int // channel each side leads to, 0 = none
	Diagnostic bool               // log which edge the pointer is on (never coordinates)
}

// Deps are the outside world.
type Deps struct {
	Switch func(ctx context.Context, channel int) error
	Logger *slog.Logger // nil discards
	// Apply stores a change of channels asked by the extension and returns the
	// new Params and the channels now in force. With nil or config.ErrChanged
	// the returned Params replace the current ones (ErrChanged means the file was
	// edited by hand and its values are adopted instead); with any other error
	// nothing changes. nil means channel changes are ignored.
	Apply func(config.Channels) (Params, config.Channels, error)
	// Announce tells the extension the channels now in force and, when err is not
	// nil, that the change was refused. It is called after every Apply.
	Announce func(config.Channels, error)
	// Connected and Disconnected are the log messages when the source of
	// pointer events starts and stops; empty means the GNOME extension ones.
	Connected, Disconnected string
}

type result struct {
	side    edge.Side
	channel int
	took    time.Duration
	err     error
}

// Run processes events until ctx ends or events is closed. A jump runs in the
// background so the loop never blocks; its result is only logged. Run itself
// never sends a jump twice: after a failure the detector is already disarmed
// and in cooldown, and repeating an order that may have gone through could make
// the mouse jump back. (The switcher does retry once inside a jump, but only
// when the write itself failed.) Run returns after the jump in progress, if
// any, has finished.
func Run(ctx context.Context, p Params, d Deps, events <-chan source.Event) error {
	log := d.Logger
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if d.Connected == "" {
		d.Connected = "extensión conectada"
	}
	if d.Disconnected == "" {
		d.Disconnected = "extensión desconectada"
	}
	det := edge.NewDetector(p.Detector)
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()

	var (
		monitors  []edge.Rect
		last      edge.Sample
		haveLast  bool
		connected bool
		onEdge    = "ninguno"
		inFlight  bool
		wg        sync.WaitGroup
		results   = make(chan result, 1)
	)
	defer wg.Wait()

	fire := func(side edge.Side, ok bool) {
		if !ok {
			return
		}
		channel := p.Channels[side]
		if channel == 0 {
			return
		}
		if inFlight {
			log.Warn("salto descartado: hay una orden en curso", "lado", side.String(), "canal", channel)
			return
		}
		inFlight = true
		wg.Add(1)
		go func() {
			defer wg.Done()
			start := time.Now()
			err := d.Switch(ctx, channel)
			results <- result{side, channel, time.Since(start), err}
		}()
	}

	reportEdge := func(s edge.Sample) {
		if !p.Diagnostic {
			return
		}
		name := "ninguno"
		if side, ok := (edge.Locate(monitors, s.X, s.Y, p.Detector.Margin) & p.Detector.Mapped).First(); ok {
			name = side.String()
		}
		if name != onEdge {
			onEdge = name
			log.Info("borde: " + name)
		}
	}

	forget := func() {
		det.Disarm()
		haveLast = false
		onEdge = "ninguno"
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-events:
			if !ok {
				return nil
			}
			switch ev.Kind {
			case source.KindMonitors:
				monitors = ev.Monitors
				det.SetMonitors(monitors)
				haveLast = false
				onEdge = "ninguno"
				if connected {
					log.Info("monitores actualizados", "monitores", len(monitors))
				} else {
					connected = true
					log.Info(d.Connected, "monitores", len(monitors))
				}
			case source.KindSample:
				last, haveLast = ev.Sample, true
				reportEdge(last)
				fire(det.Update(last, time.Now()))
			case source.KindSet:
				if d.Apply == nil {
					break
				}
				np, now, err := d.Apply(ev.Channels)
				if err == nil || errors.Is(err, config.ErrChanged) {
					p = np
					det.SetParams(p.Detector)
					forget()
					log.Info("canales cambiados desde el menú", "este_equipo", now.My, "izquierdo", now.Edges[edge.Left],
						"derecho", now.Edges[edge.Right], "superior", now.Edges[edge.Top], "inferior", now.Edges[edge.Bottom])
				}
				if err != nil {
					log.Warn("cambio de canales no aplicado", "motivo", err.Error())
				}
				if d.Announce != nil {
					d.Announce(now, err)
				}
			case source.KindLost:
				forget()
			case source.KindDisconnected:
				forget()
				if connected {
					connected = false
					log.Info(d.Disconnected)
				}
			}
		case <-timer.C:
			if haveLast {
				fire(det.Update(last, time.Now()))
			}
		case r := <-results:
			inFlight = false
			if r.err != nil {
				log.Error("el salto falló", "lado", r.side.String(), "canal", r.channel, "ms", r.took.Milliseconds(), "error", r.err)
			} else {
				log.Info("salto", "lado", r.side.String(), "canal", r.channel, "ms", r.took.Milliseconds())
			}
		}

		if deadline, ok := det.Deadline(); ok {
			timer.Reset(max(0, time.Until(deadline)))
		} else {
			timer.Stop()
		}
	}
}
