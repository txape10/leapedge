# LeapEdge

[English](README.md)

Mueve un ratón Logitech entre dos ordenadores empujando el puntero contra el
borde de la pantalla, como Logitech Flow, pero **sin ninguna red entre los
ordenadores**. LeapEdge vigila el puntero en el ordenador que estás usando y,
cuando se queda en un borde configurado, le dice al ratón que cambie a otro
canal Easy-Switch por Bluetooth (HID++ 2.0). El otro ordenador empieza a
recibir el ratón sin más.

> **Estado: inicial. En Linux (GNOME) funciona. En Windows funcionan un icono en
> la bandeja con menús de canales y una versión de consola; todavía no hay
> instalador.**

## Qué funciona hoy

- Probado con un **Logitech MX Master 3S** por **Bluetooth** en Ubuntu 26.04,
  GNOME Shell 50, Wayland, amd64. Otros ratones HID++ 2.0 con Easy-Switch
  pueden funcionar; no se ha verificado.
- Probado también en Windows 11 (amd64, dos monitores con distinto escalado):
  un icono en la bandeja (`leapedgew.exe`) con interruptor de activar y
  desactivar y los mismos menús de canales, azul si está activado y gris si no,
  y una versión de consola (`leapedge.exe -servicio`). No salta con la pantalla
  bloqueada, y al bloquear se apaga el interruptor de la bandeja.
- Salto automático al quedarse el puntero en un borde (350 ms por defecto), sin
  tecla. Arrastrar con un botón pulsado nunca salta. Las esquinas nunca saltan.
- Un icono en el panel de GNOME con un interruptor de activar/desactivar y menús
  para elegir el canal de este ordenador y a dónde lleva cada borde.
- Un servicio de usuario de systemd que arranca con tu sesión, y un instalador.

## Qué no hace

- El cursor **no** continúa de un ordenador a otro: cada uno lo muestra donde
  estaba. Eso exigiría una conexión de red entre ellos.
- No puede saber si el otro ordenador está encendido. Si saltas a uno apagado, o
  que no tiene el ratón emparejado en ese canal, pulsa el botón Easy-Switch de
  debajo del ratón para volver. El interruptor de activar/desactivar existe para
  esto.
- macOS, el receptor Bolt/Unifying, KDE y otros escritorios: todavía no. En
  Windows aún no hay instalador.
  En Wayland un programa normal no puede leer el puntero, así que cada escritorio
  necesita su propia pieza pequeña (aquí, una extensión de GNOME Shell).

## Instalar (Linux, GNOME)

Necesitas el binario `leapedge` (se compila con `go build -o bin/leapedge ./cmd/leapedge`,
Go 1.26) y esta carpeta.

```bash
./install.sh
```

Pregunta antes de hacer nada, instala solo para tu usuario y pide `sudo` una
vez, solo para una regla udev (ver Seguridad). La primera vez GNOME aún no
conoce la extensión: **cierra sesión y vuelve a entrar, y ejecuta `./install.sh`
otra vez**; la segunda ejecución solo la activa.

Después abre el icono del ratón de la barra superior, activa **Salto
automático** y elige los canales. Cada clic cierra el menú, así que cada cambio
es una apertura.

Desinstala con `./uninstall.sh`. Conserva tu configuración y la regla udev salvo
que añadas `--borrar-config` y/o `--quitar-regla-udev`.

## Windows (versión preliminar)

Compila los dos programas (Go 1.26, desde Linux o Windows):

```bash
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o bin/leapedge.exe ./cmd/leapedge
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui -X main.flavor=tray" -o bin/leapedgew.exe ./cmd/leapedge
```

Abre `leapedgew.exe`: aparece un icono junto al reloj (puede quedar escondido
bajo la flecha `^`), con el salto **desactivado**. La primera vez avisa de que
falta configurar: haz clic en él, elige el canal de este equipo (**Este
equipo**) y a dónde lleva cada borde (**Borde izquierdo**, **derecho**,
**superior**, **inferior**). Después elige **Saltar de equipo** para activarlo;
**Salir** lo cierra. Al bloquear la pantalla se desactiva otra vez.
`leapedge.exe -servicio` es lo mismo sin icono ni menús, siempre activo, en una
ventana de consola; necesita los canales ya escritos en el fichero (ver
Configuración). Solo puede estar en marcha uno de los dos. El registro está en `%LOCALAPPDATA%\leapedge\leapedge.log`. Para que
arranque con Windows, pon un acceso directo a `leapedgew.exe` en
`shell:startup`.

## Configuración

Normalmente la hace el menú. El fichero es `~/.config/leapedge/config.txt` en
Linux y `%APPDATA%\leapedge\config.txt` en Windows, un `clave = valor` por
línea, y `#` empieza un comentario:

```
my_channel = 3      # canal Easy-Switch de ESTE equipo (1 a 3)
edge.left = 1       # canal al que lleva el borde izquierdo (1 a 3, o none)
```

Otras claves: `edge.right`, `edge.top`, `edge.bottom`, `dwell_ms` (150-2000, por
defecto 350), `cooldown_ms` (300-10000, por defecto 1500), `corner_margin_px`
(0-500, por defecto 40) y `log` (`normal` o `diagnostic`). Los tiempos cambiados
a mano necesitan reiniciar (`systemctl --user restart leapedge`; en Windows,
salir y volver a abrir). Sin fichero, el servicio de GNOME y la bandeja de
Windows arrancan y esperan a que elijas los canales en el menú.

Otros comandos: `leapedge -diagnostico` (pregunta al ratón dónde está su función
de cambio de canal; no cambia nada) y `leapedge -canal N` (cambia el canal una
vez, pide confirmación).

## Seguridad

- La regla udev (`SUBSYSTEM=="hidraw", KERNELS=="0005:046D:*", TAG+="uaccess"`)
  deja que tu usuario hable con los dispositivos Logitech por Bluetooth mientras
  estás en tu sesión local. Sin ella el programa no puede abrir el ratón.
- La extensión habla con el programa por un socket Unix en un directorio privado
  (`$XDG_RUNTIME_DIR/leapedge`, modo 0700). Solo envía la posición del puntero y
  los botones del ratón, nunca teclas. El programa comprueba que el otro extremo
  es el `/usr/bin/gnome-shell` de tu usuario; es una defensa adicional, no una
  autenticación: cualquier proceso de tu usuario ya puede editar tu
  configuración o abrir el ratón.
- Sin acceso a red. La unidad del servicio se limita a sockets locales.

## Desarrollo

```bash
go test -race ./...                              # tests de Go
gjs -m gnome-extension/test/protocol_test.js     # protocolo de la extensión contra los ficheros de referencia compartidos
packaging/test-instaladores.sh                   # tests del instalador (HOME falso, comandos simulados)
```

Solo biblioteca estándar de Go, sin cgo. Estructura: `internal/hidpp` (protocolo
HID++), `internal/hid` (hidraw en Linux, API HID en Windows), `internal/edge`
(detector de borde), `internal/config`, `internal/source` (socket y protocolo
con la extensión; sondeo del cursor en Windows), `internal/service` (el bucle),
`internal/switcher` (cambio de canal), `internal/winsys` (carga las DLL del
sistema en Windows), `internal/logfile` (fichero de registro con rotación para
Windows), `internal/tray` (icono de la bandeja de Windows), `gnome-extension/`,
`packaging/`, `tools/mkicon` (dibuja los iconos de Windows; se ejecuta con
`go generate ./internal/tray`), `assets/` (fuentes SVG del icono).

## Créditos y licencia

Inspirado en [CleverSwitch](https://github.com/MikalaiBarysevich/CleverSwitch) y
[Solaar](https://github.com/pwr-Solaar/Solaar). LeapEdge no usa código de
ninguno de los dos. Ver `CREDITS.md`.

[MIT](LICENSE)
