package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/txape10/leapedge/internal/config"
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
	st, ok := prepare(configPath, stderr)
	if !ok {
		return 1
	}
	defer st.release()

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
	st.logStart(logger)
	fmt.Fprintln(stdout, "LeapEdge en marcha. Ctrl+C para salir.")

	ctx, stop := serviceContext()
	defer stop()
	serve(ctx, st.cfg, nil, logger)
	logger.Info("parada")
	return 0
}

// started is what prepare leaves ready for the console and the tray.
type started struct {
	cfg     config.Config
	release func()
	mode    string
	session string
}

func (st started) logStart(logger *slog.Logger) {
	logStart(logger, st.cfg)
	logger.Info("sistema", "escalado", st.mode, "sesión", st.session)
}

// prepare takes the session mutex, loads the settings and checks the system.
// On a problem it writes why to errw and returns ok false (mutex released).
func prepare(configPath string, errw io.Writer) (st started, ok bool) {
	release, err := singleInstance()
	if err != nil {
		if errors.Is(err, errAlreadyRunning) {
			fmt.Fprintln(errw, err)
		} else {
			fmt.Fprintln(errw, "no se pudo comprobar si LeapEdge ya está en marcha:", err)
		}
		return st, false
	}
	defer func() {
		if !ok {
			release()
		}
	}()

	cfg, resolved, loaded := loadServiceConfig(configPath, errw)
	if !loaded {
		return st, false
	}
	if !cfg.Ready() {
		where := defaultConfigShown // the real path carries the user name
		if configPath != "" {
			where = shown(resolved)
		}
		fmt.Fprintf(errw, notReadyHint, where)
		return st, false
	}

	// Before any other call to user32.
	mode, err := source.SetDPIAwareness()
	if err != nil {
		fmt.Fprintln(errw, err)
		return st, false
	}
	session, err := source.CheckSession()
	if err != nil {
		fmt.Fprintln(errw, "no puedo saber si la sesión está bloqueada:", err)
		return st, false
	}
	return started{cfg: cfg, release: release, mode: mode, session: session}, true
}

// serve polls the pointer and jumps until ctx ends. enabled is the on/off
// switch (nil: always on).
func serve(ctx context.Context, cfg config.Config, enabled func() bool, logger *slog.Logger) {
	sw := switcher.New(switcher.Deps{Enumerate: enumerate, Open: openHID, Pick: pickQuiet})
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	events := make(chan source.Event, 16)
	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		source.Poll(ctx, source.PollDeps{Cursor: source.CursorPos, Buttons: source.MouseButtonDown,
			Monitors: source.Monitors, Enabled: enabled}, events)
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
}

func openLog() (*logfile.File, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	return logfile.Open(filepath.Join(dir, "leapedge", "leapedge.log"), logMax)
}
