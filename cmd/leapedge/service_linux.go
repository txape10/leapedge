//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/txape10/leapedge/internal/config"
	"github.com/txape10/leapedge/internal/service"
	"github.com/txape10/leapedge/internal/source"
	"github.com/txape10/leapedge/internal/switcher"
)

// sourceDeps are the base settings of the socket (tests point it at a temp dir).
var sourceDeps source.Deps

func runService(configPath string, stdout, stderr io.Writer) int {
	cfg, configPath, ok := loadServiceConfig(configPath, stderr)
	if !ok {
		return 1
	}

	srv, err := source.Open(sourceDeps)
	if err != nil {
		if errors.Is(err, source.ErrAlreadyRunning) {
			fmt.Fprintln(stderr, "LeapEdge ya está en marcha en esta sesión")
		} else {
			fmt.Fprintln(stderr, "no se pudo abrir el socket de la extensión:", err)
		}
		return 1
	}

	logger := slog.New(slog.NewTextHandler(stderr, nil))
	if !cfg.Ready() {
		logger.Warn("sin configurar: no saltará hasta que elijas los canales en el menú de la extensión")
	}
	logStart(logger, cfg)
	fmt.Fprintln(stdout, "LeapEdge en marcha, esperando a la extensión de GNOME. Ctrl+C para salir.")

	sw := switcher.New(switcher.Deps{Enumerate: enumerate, Open: openHID})
	ctx, stop := serviceContext()
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	events := make(chan source.Event, 16)
	srvDone := make(chan error, 1)
	go func() {
		srvDone <- srv.Run(ctx, events)
		cancel() // if the socket ends by itself, so does the service
	}()

	store := &config.Store{Path: configPath}
	srv.Publish(source.FormatConfig(cfg.Channels()))
	deps := service.Deps{
		Switch: sw.Switch,
		Logger: logger,
		// Both run in the service loop, the only user of cfg.
		Apply: func(ch config.Channels) (service.Params, config.Channels, error) {
			next, err := store.Set(cfg, ch)
			if err == nil || errors.Is(err, config.ErrChanged) {
				cfg = next
			}
			return paramsOf(cfg), cfg.Channels(), err
		},
		Announce: func(ch config.Channels, err error) {
			srv.Publish(source.FormatConfig(ch))
			if err != nil {
				srv.Reply(source.FormatError(err))
			}
		},
	}
	service.Run(ctx, paramsOf(cfg), deps, events)

	cancel()
	if err := <-srvDone; err != nil {
		logger.Error("el socket de la extensión terminó con error", "error", err)
		return 1
	}
	return 0
}
