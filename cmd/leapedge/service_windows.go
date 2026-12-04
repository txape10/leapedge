package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/txape10/leapedge/internal/logfile"
	"github.com/txape10/leapedge/internal/service"
	"github.com/txape10/leapedge/internal/source"
	"github.com/txape10/leapedge/internal/switcher"
)

const (
	logMax = 1 << 20 // bytes before leapedge.log becomes leapedge.log.1

	defaultConfigShown = `%APPDATA%\leapedge\config.txt`
	notReadyHint       = `falta configurar: escribe en %s el canal de este equipo y a dónde lleva cada borde, por ejemplo:
my_channel = 1
edge.right = 3
`
)

// runService polls the pointer and jumps when it rests on a configured edge.
// It is always on while it runs (Ctrl+C stops it); the lock screen and UAC
// prompts already count as a lost pointer.
func runService(configPath string, stdout, stderr io.Writer) int {
	release, err := singleInstance()
	if err != nil {
		if errors.Is(err, errAlreadyRunning) {
			fmt.Fprintln(stderr, err)
		} else {
			fmt.Fprintln(stderr, "no se pudo comprobar si LeapEdge ya está en marcha:", err)
		}
		return 1
	}
	defer release()

	cfg, resolved, ok := loadServiceConfig(configPath, stderr)
	if !ok {
		return 1
	}
	if !cfg.Ready() {
		where := defaultConfigShown // the real path carries the user name
		if configPath != "" {
			where = shown(resolved)
		}
		fmt.Fprintf(stderr, notReadyHint, where)
		return 1
	}

	// Before any other call to user32.
	mode, err := source.SetDPIAwareness()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	session, err := source.CheckSession()
	if err != nil {
		fmt.Fprintln(stderr, "no puedo saber si la sesión está bloqueada:", err)
		return 1
	}

	// Screen and file are separate handlers: one failing does not silence
	// the other, which io.MultiWriter would do.
	handlers := []slog.Handler{slog.NewTextHandler(stderr, nil)}
	if lf, err := openLog(); err != nil {
		fmt.Fprintln(stderr, "no se pudo abrir el fichero de registro; sigo solo en pantalla:", plain(err))
	} else {
		defer lf.Close()
		handlers = append(handlers, slog.NewTextHandler(lf, nil))
	}
	logger := slog.New(slog.NewMultiHandler(handlers...))
	logStart(logger, cfg)
	logger.Info("sistema", "escalado", mode, "sesión", session)
	fmt.Fprintln(stdout, "LeapEdge en marcha. Ctrl+C para salir.")

	sw := switcher.New(switcher.Deps{Enumerate: enumerate, Open: openHID, Pick: pickQuiet})
	ctx, stop := serviceContext()
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	events := make(chan source.Event, 16)
	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		source.Poll(ctx, source.PollDeps{Cursor: source.CursorPos, Buttons: source.MouseButtonDown, Monitors: source.Monitors}, events)
		cancel() // Poll only ends with ctx, but if it did, so would the service
	}()

	service.Run(ctx, paramsOf(cfg), service.Deps{
		Switch:       sw.Switch,
		Logger:       logger,
		Connected:    "sondeo activo",
		Disconnected: "salto desactivado",
	}, events)

	cancel()
	<-pollDone
	logger.Info("parada")
	return 0
}

func openLog() (*logfile.File, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	return logfile.Open(filepath.Join(dir, "leapedge", "leapedge.log"), logMax)
}
