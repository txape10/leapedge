//go:build linux

package main

import "fmt"

const (
	usage         = "uso: leapedge -servicio [-config ruta]\n     leapedge -diagnostico [-dispositivo /dev/hidrawN]\n     leapedge -canal 1|2|3 [-dispositivo /dev/hidrawN]"
	deviceExample = "nodo hidraw, por ejemplo /dev/hidraw2"
)

func permissionHint(path string) string {
	return fmt.Sprintf("sin permiso para abrir %s: falta la regla udev (70-leapedge.rules) o no es tu sesión", path)
}
