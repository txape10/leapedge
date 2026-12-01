#!/usr/bin/env bash
# Instala LeapEdge para tu usuario: programa, extensión de GNOME y servicio.
# Se puede ejecutar más de una vez: solo hace lo que falte.
set -euo pipefail

AQUI=$(dirname "$(readlink -f "$0")")
UUID="leapedge@txape10.github.io"
DATOS=${XDG_DATA_HOME:-$HOME/.local/share}
CONF=${XDG_CONFIG_HOME:-$HOME/.config}
BIN_ORIGEN="$AQUI/bin/leapedge"
EXT_ORIGEN="$AQUI/gnome-extension/$UUID"
UNIDAD_ORIGEN="$AQUI/packaging/leapedge.service"
REGLA_ORIGEN="$AQUI/packaging/70-leapedge.rules"
BIN_DESTINO="$HOME/.local/bin/leapedge"
EXT_DESTINO="$DATOS/gnome-shell/extensions/$UUID"
UNIDAD_DESTINO="$CONF/systemd/user/leapedge.service"
CONFIG="$CONF/leapedge/config.txt"
REGLA_DESTINO=/etc/udev/rules.d/70-leapedge.rules
# Solo para las pruebas del propio instalador: otra ruta, y respuestas por stdin.
if [ "${LEAPEDGE_PRUEBAS:-}" = 1 ] && [ -n "${LEAPEDGE_UDEV_RULE:-}" ]; then
    REGLA_DESTINO="$LEAPEDGE_UDEV_RULE"
fi
TOTAL=8

paso() { printf '\nPaso %s de %s: %s\n' "$1" "$TOTAL" "$2"; }
dato() { printf '  %s\n' "$1"; }
aviso() { printf '  AVISO: %s\n' "$1"; }
salir() { printf '\nNo se ha cambiado nada más. %s\n' "$1" >&2; exit 1; }

# ¿Conoce GNOME la extensión? (sin tuberías: con pipefail, grep -q podría dar un falso fallo)
conocida() {
    local lista
    lista=$(gnome-extensions list 2> /dev/null || true)
    grep -qx "$UUID" <<< "$lista"
}

# Pregunta sí/no; por defecto, no.
preguntar() {
    local respuesta
    if [ -t 0 ]; then
        read -r -p "  $1 [s/N] " respuesta || respuesta=""
    elif [ "${LEAPEDGE_PRUEBAS:-}" = 1 ]; then
        read -r respuesta || respuesta=""
    else
        salir "Ejecútalo desde una terminal, para poder preguntarte."
    fi
    case "$respuesta" in s | S | si | SI | sí | Sí) return 0 ;; *) return 1 ;; esac
}

echo "LeapEdge: instalación"

# ---------------------------------------------------------------- comprobaciones
paso 1 "comprobar el equipo (todavía no se cambia nada)"
[ "$(id -u)" -ne 0 ] || salir "No lo ejecutes como administrador (root): hazlo con tu usuario normal."
[ "$(uname -m)" = x86_64 ] || salir "El programa incluido es para equipos de 64 bits (x86_64) y este es $(uname -m)."
for f in "$EXT_ORIGEN/metadata.json" "$UNIDAD_ORIGEN" "$REGLA_ORIGEN"; do
    [ -r "$f" ] || salir "Falta el fichero $f: el paquete está incompleto."
done
if [ ! -x "$BIN_ORIGEN" ]; then
    salir "Falta $BIN_ORIGEN. Si estás en el código fuente, compílalo con: go build -o bin/leapedge ./cmd/leapedge"
fi
systemctl --user show-environment > /dev/null 2>&1 || salir "El servicio de usuario de systemd no responde. Ejecútalo desde tu sesión gráfica, no por ssh ni con su."
[ -n "${XDG_RUNTIME_DIR:-}" ] || salir "No hay XDG_RUNTIME_DIR: ejecútalo desde tu sesión gráfica."
command -v gnome-shell > /dev/null 2>&1 || salir "No encuentro GNOME Shell. Este instalador es solo para GNOME."
command -v gnome-extensions > /dev/null 2>&1 || salir "No encuentro el programa gnome-extensions."
if [ "$(readlink -f "$(command -v gnome-shell)")" != /usr/bin/gnome-shell ]; then
    aviso "gnome-shell no está en /usr/bin/gnome-shell: el programa solo acepta a la extensión si viene de esa ruta."
fi
[ "${XDG_SESSION_TYPE:-}" = wayland ] || aviso "Tu sesión no es Wayland (es '${XDG_SESSION_TYPE:-desconocida}'); solo se ha probado en Wayland."
if gsettings get org.gnome.shell disable-user-extensions 2> /dev/null | grep -q true; then
    aviso "Las extensiones de usuario están desactivadas en GNOME; LeapEdge no funcionará hasta que las actives."
fi
dato "Equipo correcto."

# ---------------------------------------------------------------- versión de GNOME
paso 2 "comprobar la versión de GNOME"
version=$(gnome-shell --version 2> /dev/null | grep -oE '[0-9]+' | head -n 1 || true)
if [ -z "$version" ]; then
    aviso "No he podido leer la versión de GNOME."
    preguntar "¿Sigo con la instalación de todos modos?" || salir "Instalación cancelada."
elif grep '"shell-version"' "$EXT_ORIGEN/metadata.json" | grep -qE "\"$version(\.[0-9]+)?\""; then
    dato "GNOME $version: la extensión lo declara compatible."
else
    aviso "Tu GNOME es la versión $version y la extensión no la declara compatible: GNOME no la cargará."
    dato "No voy a modificar la extensión a ciegas. Quien mantiene LeapEdge debe probarla en esa versión."
    preguntar "¿Instalo el resto de todos modos?" || salir "Instalación cancelada."
fi

# ---------------------------------------------------------------- resumen
paso 3 "confirmar"
dato "Voy a copiar:"
dato "  el programa            -> $BIN_DESTINO"
dato "  la extensión de GNOME  -> $EXT_DESTINO"
dato "  el servicio de usuario -> $UNIDAD_DESTINO (se activa al iniciar sesión)"
dato "  la regla de acceso al ratón -> $REGLA_DESTINO (con sudo, si hace falta; te preguntaré)"
if [ -e "$CONFIG" ] || [ -L "$CONFIG" ]; then
    dato "Tu configuración ($CONFIG) no se toca."
else
    dato "No tienes configuración: se elegirán los canales después, desde el menú del icono del ratón."
fi
preguntar "¿Continúo?" || salir "Instalación cancelada."

# ---------------------------------------------------------------- programa
paso 4 "instalar el programa"
if systemctl --user is-active --quiet leapedge.service 2> /dev/null; then
    dato "LeapEdge está en marcha: lo paro para actualizarlo."
    systemctl --user stop leapedge.service
fi
mkdir -p "$(dirname "$BIN_DESTINO")"
if [ -f "$BIN_DESTINO" ] && cmp -s "$BIN_ORIGEN" "$BIN_DESTINO"; then
    dato "Sin cambios: ya estaba instalado."
else
    install -m 755 "$BIN_ORIGEN" "$BIN_DESTINO.nuevo"
    mv -f "$BIN_DESTINO.nuevo" "$BIN_DESTINO"
    dato "Programa instalado."
fi

# ---------------------------------------------------------------- configuración
paso 5 "configuración"
if [ -e "$CONFIG" ] || [ -L "$CONFIG" ]; then
    dato "Mantengo tu configuración."
else
    dato "Sin configuración todavía: el programa arrancará esperando, sin saltar."
    dato "Elige los canales en el menú del icono del ratón de la barra superior."
fi

# ---------------------------------------------------------------- extensión
paso 6 "instalar la extensión de GNOME"
ya_estaba=no
[ -d "$EXT_DESTINO" ] && ya_estaba=si
if [ "$ya_estaba" = si ] && diff -rq "$EXT_ORIGEN" "$EXT_DESTINO" > /dev/null 2>&1; then
    dato "Sin cambios: ya estaba instalada."
else
    mkdir -p "$(dirname "$EXT_DESTINO")"
    rm -rf "$EXT_DESTINO.nuevo" "$EXT_DESTINO.viejo"
    cp -r "$EXT_ORIGEN" "$EXT_DESTINO.nuevo"
    if [ -d "$EXT_DESTINO" ]; then mv "$EXT_DESTINO" "$EXT_DESTINO.viejo"; fi
    mv "$EXT_DESTINO.nuevo" "$EXT_DESTINO"
    rm -rf "$EXT_DESTINO.viejo"
    dato "Extensión copiada."
    if [ "$ya_estaba" = si ]; then
        aviso "GNOME sigue usando la versión anterior hasta que cierres sesión y vuelvas a entrar."
    fi
fi
cierra_sesion=no
if conocida; then
    if gnome-extensions enable "$UUID" 2> /dev/null; then
        dato "Extensión activada."
    else
        aviso "No he podido activar la extensión; actívala con: gnome-extensions enable $UUID"
    fi
else
    cierra_sesion=si
    dato "GNOME aún no conoce la extensión (es lo normal la primera vez en Wayland)."
fi

# ---------------------------------------------------------------- servicio
paso 7 "instalar el servicio de usuario"
mkdir -p "$(dirname "$UNIDAD_DESTINO")"
if [ -f "$UNIDAD_DESTINO" ] && cmp -s "$UNIDAD_ORIGEN" "$UNIDAD_DESTINO"; then
    dato "Unidad sin cambios."
else
    install -m 644 "$UNIDAD_ORIGEN" "$UNIDAD_DESTINO"
    dato "Unidad copiada."
fi
systemctl --user daemon-reload
systemctl --user enable leapedge.service > /dev/null 2>&1
systemctl --user restart leapedge.service
sleep 2
if systemctl --user is-active --quiet leapedge.service; then
    dato "Servicio en marcha."
else
    aviso "El servicio no está en marcha. Mira el motivo con: journalctl --user -u leapedge -n 20"
fi

# ---------------------------------------------------------------- regla udev
paso 8 "permiso para acceder al ratón (regla udev)"
if [ -f "$REGLA_DESTINO" ] && cmp -s "$REGLA_ORIGEN" "$REGLA_DESTINO"; then
    dato "Ya está instalada."
else
    dato "Hace falta una regla que deje a tu usuario hablar con el ratón Logitech por Bluetooth,"
    dato "solo mientras estás en tu sesión. Se instala en $REGLA_DESTINO y necesita sudo."
    if [ -f "$REGLA_DESTINO" ]; then
        aviso "Ya existe un fichero distinto en esa ruta; se sobrescribiría."
    fi
    if preguntar "¿Instalo la regla con sudo?"; then
        if sudo install -m 644 "$REGLA_ORIGEN" "$REGLA_DESTINO" &&
            sudo udevadm control --reload &&
            sudo udevadm trigger --subsystem-match=hidraw --action=change; then
            dato "Regla instalada. Si el ratón no responde, apágalo y enciéndelo."
        else
            aviso "No se pudo instalar la regla (¿contraseña incorrecta o cancelado?). Vuelve a ejecutar este instalador cuando quieras."
        fi
    else
        aviso "Sin la regla, el programa no podrá abrir el ratón. Vuelve a ejecutar este instalador cuando quieras."
    fi
fi

# ---------------------------------------------------------------- final
printf '\nListo.\n'
if [ "$cierra_sesion" = si ]; then
    echo "Falta un paso: cierra sesión y vuelve a entrar para que GNOME cargue la extensión,"
    echo "y después ejecuta otra vez ./install.sh (solo activará la extensión)."
else
    echo "Abre el icono del ratón de la barra superior, activa «Salto automático» y elige los canales."
fi
echo "Para desinstalar: ./uninstall.sh"
