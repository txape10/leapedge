//go:build linux

package main

import (
	"fmt"
	"io"
)

const (
	usage         = "uso: leapedge -servicio [-config ruta]\n     leapedge -bordes (solo Windows)\n     leapedge -diagnostico [-dispositivo /dev/hidrawN]\n     leapedge -canal 1|2|3 [-dispositivo /dev/hidrawN]"
	deviceExample = "nodo hidraw, por ejemplo /dev/hidraw2"
)

func permissionHint(path string) string {
	return fmt.Sprintf("sin permiso para abrir %s: falta la regla udev (70-leapedge.rules) o no es tu sesión", path)
}

func runEdges(_, stderr io.Writer) int {
	fmt.Fprintln(stderr, "-bordes solo existe en Windows; en Linux pon log = diagnostic en la configuración")
	return 1
}
