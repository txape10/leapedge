//go:build linux

// Command leapedge. It has three actions on a Logitech device connected by
// Bluetooth: -diagnostico asks where its CHANGE_HOST feature lives (harmless),
// -canal N switches its Easy-Switch channel after asking for confirmation, and
// -servicio jumps by itself when the pointer rests on a configured screen edge.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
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
	"github.com/txape10/leapedge/internal/hidpp"
	"github.com/txape10/leapedge/internal/service"
	"github.com/txape10/leapedge/internal/source"
	"github.com/txape10/leapedge/internal/switcher"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

// Replaced by tests so run can be checked without hardware.
var (
	enumerate  = hid.Enumerate
	openHID    = hid.Open
	sourceDeps source.Deps // base settings of the socket (tests point it at a temp dir)
	// serviceContext is cancelled by SIGINT or SIGTERM.
	serviceContext = func() (context.Context, context.CancelFunc) {
		return signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	}
)

const usage = "uso: leapedge -servicio [-config ruta]\n     leapedge -diagnostico [-dispositivo /dev/hidrawN]\n     leapedge -canal 1|2|3 [-dispositivo /dev/hidrawN]"

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("leapedge", flag.ContinueOnError)
	fs.SetOutput(stderr)
	diag := fs.Bool("diagnostico", false, "pregunta al ratón dónde está la función de cambio de canal (no cambia de canal)")
	channel := fs.Int("canal", 0, "canal Easy-Switch al que pasar el ratón (1, 2 o 3); pide confirmación")
	serve := fs.Bool("servicio", false, "salta solo cuando el cursor se queda en un borde configurado (necesita la extensión de GNOME)")
	configPath := fs.String("config", "", "fichero de configuración para -servicio (por defecto ~/.config/leapedge/config.txt)")
	path := fs.String("dispositivo", "", "nodo hidraw a usar, por ejemplo /dev/hidraw2 (si hay más de un dispositivo)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	channelGiven := false
	fs.Visit(func(f *flag.Flag) { channelGiven = channelGiven || f.Name == "canal" })
	actions := 0
	for _, on := range []bool{*diag, channelGiven, *serve} {
		if on {
			actions++
		}
	}
	// stray arguments, not exactly one action, or options of another action
	if fs.NArg() > 0 || actions != 1 || (*configPath != "" && !*serve) || (*serve && *path != "") {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	if channelGiven && (*channel < 1 || *channel > int(hidpp.MaxHost)+1) {
		fmt.Fprintf(stderr, "el canal debe ser 1, 2 o 3 (has puesto %d)\n", *channel)
		return 2
	}

	if *serve {
		return runService(*configPath, stdout, stderr)
	}

	devs, err := enumerate()
	if err != nil {
		fmt.Fprintln(stderr, "no se pudo listar los dispositivos:", err)
		return 1
	}
	dev, err := pickDevice(devs, *path)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintf(stdout, "Dispositivo: %s (%s)\n", dev.Path, dev.Name)

	if channelGiven {
		fmt.Fprintf(stdout, "El ratón pasará al canal %d y dejará de responder en este equipo.\n"+
			"Para volver, pulsa el botón de debajo del ratón hasta que se encienda la luz del canal de este equipo.\n"+
			"Escribe si y pulsa Intro para continuar: ", *channel)
		answer, err := bufio.NewReader(stdin).ReadString('\n')
		if (err != nil && !errors.Is(err, io.EOF)) || !strings.EqualFold(strings.TrimSpace(answer), "si") {
			fmt.Fprintln(stderr, "\ncancelado, no se ha enviado nada")
			return 1
		}
	}

	t, err := openHID(dev.Path)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			fmt.Fprintf(stderr, "sin permiso para abrir %s: falta la regla udev (70-leapedge.rules) o no es tu sesión\n", dev.Path)
		} else {
			fmt.Fprintln(stderr, "no se pudo abrir el dispositivo:", err)
		}
		return 1
	}
	defer t.Close()

	conn := hidpp.NewConn(t, hidpp.DeviceDirect)
	index, err := conn.FeatureIndex(hidpp.FeatureChangeHost)
	if err != nil {
		fmt.Fprintln(stderr, "no se obtuvo el índice de la función de cambio de canal:", err)
		return 1
	}
	if !channelGiven {
		fmt.Fprintf(stdout, "Cambio de canal (0x%04X) en el índice 0x%02X\n", hidpp.FeatureChangeHost, index)
		return 0
	}

	// No retry and no read afterwards: the mouse does not answer, and sending
	// twice could make it jump twice.
	if err := conn.SetCurrentHost(index, byte(*channel-1)); err != nil {
		fmt.Fprintf(stderr, "no se pudo enviar la orden: %v\nSi el ratón ya no mueve el cursor aquí, puede que haya cambiado igualmente.\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Orden enviada al canal %d\n", *channel)
	return 0
}

func pickDevice(devs []hid.DeviceInfo, path string) (hid.DeviceInfo, error) {
	return switcher.PickDevice(devs, path)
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
