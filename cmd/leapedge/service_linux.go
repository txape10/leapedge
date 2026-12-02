//go:build linux

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/txape10/leapedge/internal/config"
	"github.com/txape10/leapedge/internal/edge"
	"github.com/txape10/leapedge/internal/service"
	"github.com/txape10/leapedge/internal/source"
	"github.com/txape10/leapedge/internal/switcher"
)

var (
	sourceDeps source.Deps // base settings of the socket (tests point it at a temp dir)
	// serviceContext is cancelled by SIGINT or SIGTERM.
	serviceContext = func() (context.Context, context.CancelFunc) {
		return signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	}
)

func defaultConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "leapedge", "config.txt"), nil
}

// plain drops the path from a file error: the path may carry the home directory.
func plain(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

// shown hides the home directory, so messages do not carry the user name.
func shown(path string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(path, home+string(filepath.Separator)) {
		return "~" + path[len(home):]
	}
	return path
}

func runService(configPath string, stdout, stderr io.Writer) int {
	if configPath == "" {
		p, err := defaultConfigPath()
		if err != nil {
			fmt.Fprintln(stderr, "no se encontró la carpeta de configuración; usa -config ruta:", err)
			return 1
		}
		configPath = p
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		fmt.Fprintf(stderr, "configuración no válida (%s): %v\n", shown(configPath), plain(err))
		return 1
	}
	if cfg.Trigger == "key" {
		fmt.Fprintln(stderr, "trigger = key aún no está disponible en Linux; usa trigger = dwell")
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
	logger.Info("arranque", "versión", version, "my_channel", cfg.MyChannel,
		"izquierdo", cfg.Edges[edge.Left], "derecho", cfg.Edges[edge.Right],
		"superior", cfg.Edges[edge.Top], "inferior", cfg.Edges[edge.Bottom],
		"trigger", cfg.Trigger, "permanencia_ms", cfg.Dwell.Milliseconds(),
		"enfriamiento_ms", cfg.Cooldown.Milliseconds(), "margen_esquina_px", cfg.CornerMargin, "log", cfg.Log)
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

	paramsOf := func(c config.Config) service.Params {
		return service.Params{
			Detector:   edge.Params{Dwell: c.Dwell, Cooldown: c.Cooldown, Margin: c.CornerMargin, Mapped: c.Mapped()},
			Channels:   c.Edges,
			Diagnostic: c.Log == "diagnostic",
		}
	}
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
