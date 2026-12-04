//go:build windows

package main

import "fmt"

const (
	usage         = "uso: leapedge -servicio [-config ruta]\n     leapedge -bordes\n     leapedge -diagnostico [-dispositivo ruta]\n     leapedge -canal 1|2|3 [-dispositivo ruta]"
	deviceExample = "ruta del dispositivo, tal como la muestra -diagnostico"
	serviceHelp   = "salta solo cuando el cursor se queda en un borde configurado"
	configHelp    = "fichero de configuración para -servicio (por defecto %APPDATA%\\leapedge\\config.txt)"
)

func permissionHint(path string) string {
	return fmt.Sprintf("sin permiso para abrir %s: otro programa lo tiene abierto o tu usuario no puede usarlo", path)
}
