// Command leapedge. It has three actions on a Logitech device connected by
// Bluetooth: -diagnostico asks where its CHANGE_HOST feature lives (harmless),
// -canal N switches its Easy-Switch channel after asking for confirmation, and
// -servicio jumps by itself when the pointer rests on a configured screen edge.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/txape10/leapedge/internal/hid"
	"github.com/txape10/leapedge/internal/hidpp"
	"github.com/txape10/leapedge/internal/switcher"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

// flavor "tray" (set with -ldflags "-X main.flavor=tray", together with
// -H windowsgui) makes leapedgew.exe: the notification-area version.
var flavor = ""

// Replaced by tests so run can be checked without hardware.
var (
	enumerate = hid.Enumerate
	openHID   = hid.Open
)

func main() {
	if flavor == "tray" {
		os.Exit(runTray(os.Args[1:]))
	}
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("leapedge", flag.ContinueOnError)
	fs.SetOutput(stderr)
	diag := fs.Bool("diagnostico", false, "pregunta al ratón dónde está la función de cambio de canal (no cambia de canal)")
	channel := fs.Int("canal", 0, "canal Easy-Switch al que pasar el ratón (1, 2 o 3); pide confirmación")
	edges := fs.Bool("bordes", false, "durante un minuto dice en qué borde está el cursor (solo Windows; no toca el ratón)")
	serve := fs.Bool("servicio", false, serviceHelp)
	configPath := fs.String("config", "", configHelp)
	path := fs.String("dispositivo", "", "dispositivo a usar: "+deviceExample+" (si hay más de uno)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	channelGiven := false
	fs.Visit(func(f *flag.Flag) { channelGiven = channelGiven || f.Name == "canal" })
	actions := 0
	for _, on := range []bool{*diag, channelGiven, *serve, *edges} {
		if on {
			actions++
		}
	}
	// stray arguments, not exactly one action, or options of another action
	if fs.NArg() > 0 || actions != 1 || (*configPath != "" && !*serve) || ((*serve || *edges) && *path != "") {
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
	if *edges {
		return runEdges(stdout, stderr)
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
			fmt.Fprintln(stderr, permissionHint(dev.Path))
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
