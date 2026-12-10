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
	"github.com/txape10/leapedge/internal/hid"
	"github.com/txape10/leapedge/internal/service"
	"github.com/txape10/leapedge/internal/switcher"
)

// serviceContext is cancelled by SIGINT or SIGTERM (on Windows: Ctrl+C or
// Ctrl+Break, and closing the console, logging off or shutting down).
var serviceContext = func() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
}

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

// loadServiceConfig resolves the path (empty means the default one) and loads
// the settings. On a problem it writes why to stderr and returns ok false.
func loadServiceConfig(path string, stderr io.Writer) (cfg config.Config, resolved string, ok bool) {
	if path == "" {
		p, err := defaultConfigPath()
		if err != nil {
			fmt.Fprintln(stderr, "no se encontró la carpeta de configuración; usa -config ruta:", err)
			return cfg, "", false
		}
		path = p
	}
	cfg, err := config.Load(path)
	if err != nil {
		fmt.Fprintf(stderr, "configuración no válida (%s): %v\n", shown(path), plain(err))
		return cfg, path, false
	}
	if cfg.Trigger == "key" {
		fmt.Fprintln(stderr, "trigger = key aún no está disponible; usa trigger = dwell")
		return cfg, path, false
	}
	return cfg, path, true
}

// channelApplier is service.Deps.Apply for a menu: it saves the channels with
// store and keeps *cfg up to date. Like Apply, it runs only in the service
// loop, the only user of *cfg.
func channelApplier(store *config.Store, cfg *config.Config) func(config.Channels) (service.Params, config.Channels, error) {
	return func(ch config.Channels) (service.Params, config.Channels, error) {
		next, err := store.Set(*cfg, ch)
		if err == nil || errors.Is(err, config.ErrChanged) {
			*cfg = next
		}
		return paramsOf(*cfg), cfg.Channels(), err
	}
}

func paramsOf(c config.Config) service.Params {
	return service.Params{
		Detector:   edge.Params{Dwell: c.Dwell, Cooldown: c.Cooldown, Margin: c.CornerMargin, Mapped: c.Mapped()},
		Channels:   c.Edges,
		Diagnostic: c.Log == "diagnostic",
	}
}

func logStart(logger *slog.Logger, cfg config.Config) {
	logger.Info("arranque", "versión", version, "my_channel", cfg.MyChannel,
		"izquierdo", cfg.Edges[edge.Left], "derecho", cfg.Edges[edge.Right],
		"superior", cfg.Edges[edge.Top], "inferior", cfg.Edges[edge.Bottom],
		"trigger", cfg.Trigger, "permanencia_ms", cfg.Dwell.Milliseconds(),
		"enfriamiento_ms", cfg.Cooldown.Milliseconds(), "margen_esquina_px", cfg.CornerMargin, "log", cfg.Log)
}

// pickQuiet is switcher.PickDevice for the service log: on Windows a device
// path carries an identifier of the mouse, so its errors give only counts and
// names (VID:PID there). -diagnostico keeps the paths, which it needs.
func pickQuiet(devs []hid.DeviceInfo) (hid.DeviceInfo, error) {
	d, err := switcher.PickDevice(devs, "")
	if err == nil {
		return d, nil
	}
	var names []string
	unreadable := 0
	for _, x := range devs {
		if x.Err != nil {
			unreadable++
		}
		if x.HIDPP {
			names = append(names, x.Name)
		}
	}
	if len(names) == 0 {
		msg := "no hay ningún dispositivo Logitech con HID++ (¿ratón conectado por Bluetooth a este equipo?)"
		if unreadable > 0 {
			msg += fmt.Sprintf("; %d dispositivos no se pudieron leer", unreadable)
		}
		return hid.DeviceInfo{}, errors.New(msg)
	}
	return hid.DeviceInfo{}, fmt.Errorf("hay %d dispositivos Logitech con HID++ (%s); deja conectado solo uno",
		len(names), strings.Join(names, ", "))
}
