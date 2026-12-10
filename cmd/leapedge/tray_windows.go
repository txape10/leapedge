//go:build windows && (amd64 || arm64)

package main

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/txape10/leapedge/internal/config"
	"github.com/txape10/leapedge/internal/source"
	"github.com/txape10/leapedge/internal/tray"
)

// stopWait bounds how long Exit waits for a jump in progress.
const stopWait = 5 * time.Second

// runTray is leapedgew.exe: the same service behind a notification-area icon,
// whose menu also sets the channels (saved in the configuration file). It
// starts with the jump off; locking the session turns it off again. It starts
// without channels too, to choose them in the menu. There is no console, so
// problems go to a dialog and the log goes only to the file.
func runTray(args []string) int {
	configPath, err := parseTrayArgs(args)
	if err != nil {
		tray.MessageBox(err.Error(), true)
		return 2
	}
	var why bytes.Buffer
	st, ok := prepare(configPath, &why)
	if !ok {
		tray.MessageBox(strings.TrimSpace(why.String()), false)
		return 1
	}
	defer st.release()

	logger := slog.New(slog.DiscardHandler)
	if lf, err := openLog(); err != nil {
		tray.MessageBox("no se pudo abrir el fichero de registro; sigo sin registro: "+plain(err).Error(), true)
	} else {
		defer lf.Close()
		logger = slog.New(slog.NewTextHandler(lf, nil))
	}
	st.logStart(logger)
	logger.Info("bandeja en marcha", "salto", "desactivado")
	notice := ""
	if !st.cfg.Ready() {
		logger.Warn("sin configurar: no saltará hasta que elijas los canales en el menú del icono")
		notice = "Falta configurar LeapEdge: en el menú de su icono, junto al reloj, elige el canal de este equipo y a dónde lleva cada borde."
	}

	var enabled atomic.Bool // off until the user turns it on
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg := st.cfg // from here on, only the service loop touches it (through apply)
	events := make(chan source.Event, 16)
	apply := channelApplier(&config.Store{Path: st.path}, &cfg)
	served := make(chan struct{})
	go func() {
		defer close(served)
		serve(ctx, st.cfg, logger, serveOptions{Enabled: enabled.Load, Events: events, Apply: apply, Announce: tray.Announce})
	}()
	set := func(ch config.Channels) bool {
		select {
		case events <- source.Event{Kind: source.KindSet, Channels: ch}:
			return true
		default: // never block the GUI thread
			return false
		}
	}

	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		enabled.Store(false)
		cancel()
		select {
		case <-served:
		case <-time.After(stopWait):
			logger.Warn("el servicio no terminó a tiempo")
		}
		logger.Info("parada")
	}
	if err := tray.Run(tray.Options{Enabled: &enabled, Channels: st.cfg.Channels(), Set: set, Notice: notice, Logger: logger, Stop: stop, Done: served}); err != nil {
		stop()
		logger.Error("bandeja", "error", err.Error())
		tray.MessageBox("no se pudo poner el icono en la bandeja: "+err.Error(), false)
		return 1
	}
	stop() // already done by the icon; kept for safety
	return 0
}
