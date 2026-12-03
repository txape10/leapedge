//go:build windows

package main

import (
	"fmt"
	"io"
)

const (
	usage         = "uso: leapedge -bordes\n     leapedge -diagnostico [-dispositivo ruta]\n     leapedge -canal 1|2|3 [-dispositivo ruta]"
	deviceExample = "ruta del dispositivo, tal como la muestra -diagnostico"
)

func permissionHint(path string) string {
	return fmt.Sprintf("sin permiso para abrir %s: otro programa lo tiene abierto o tu usuario no puede usarlo", path)
}

// runService is not available on Windows yet (phase 1c).
func runService(_ string, _, stderr io.Writer) int {
	fmt.Fprintln(stderr, "-servicio aún no está disponible en Windows")
	return 1
}
