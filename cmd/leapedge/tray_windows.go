//go:build windows && (amd64 || arm64)

package main

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/txape10/leapedge/internal/tray"
)

// stopWait bounds how long Exit waits for a jump in progress.
const stopWait = 5 * time.Second

// runTray is leapedgew.exe: the same service behind a notification-area icon.
// It starts with the jump off; locking the session turns it off again. There
// is no console, so problems go to a dialog and the log goes only to the file.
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

	var enabled atomic.Bool // off until the user turns it on
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	served := make(chan struct{})
	go func() {
		defer close(served)
		serve(ctx, st.cfg, enabled.Load, logger)
	}()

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
	if err := tray.Run(tray.Options{Enabled: &enabled, Logger: logger, Stop: stop, Done: served}); err != nil {
		stop()
		logger.Error("bandeja", "error", err.Error())
		tray.MessageBox("no se pudo poner el icono en la bandeja: "+err.Error(), false)
		return 1
	}
	stop() // already done by the icon; kept for safety
	return 0
}
