#!/usr/bin/env bash
# Quita LeapEdge de tu usuario. No borra tu configuración ni la regla de acceso
# al ratón salvo que lo pidas: --borrar-config y --quitar-regla-udev.
set -euo pipefail

UUID="leapedge@txape10.github.io"
if [ -z "${HOME:-}" ]; then echo "No hay HOME definido." >&2; exit 1; fi
DATOS=${XDG_DATA_HOME:-$HOME/.local/share}
CONF=${XDG_CONFIG_HOME:-$HOME/.config}
BIN="$HOME/.local/bin/leapedge"
EXT="$DATOS/gnome-shell/extensions/$UUID"
UNIDAD="$CONF/systemd/user/leapedge.service"
CARPETA_CONFIG="$CONF/leapedge"
REGLA=/etc/udev/rules.d/70-leapedge.rules
# Solo para las pruebas del propio instalador.
if [ "${LEAPEDGE_PRUEBAS:-}" = 1 ] && [ -n "${LEAPEDGE_UDEV_RULE:-}" ]; then
    REGLA="$LEAPEDGE_UDEV_RULE"
fi

borrar_config=no
quitar_regla=no
for a in "$@"; do
    case "$a" in
        --borrar-config) borrar_config=si ;;
        --quitar-regla-udev) quitar_regla=si ;;
        *) echo "Uso: ./uninstall.sh [--borrar-config] [--quitar-regla-udev]" >&2; exit 2 ;;
    esac
done

conocida() {
    local lista
    lista=$(gnome-extensions list 2> /dev/null || true)
    grep -qx "$UUID" <<< "$lista"
}

dato() { printf '  %s\n' "$1"; }
salir() { printf '%s\n' "$1" >&2; exit 1; }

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

# Solo se borra lo que acaba como se espera, nunca una ruta vacía o corta.
borrar() {
    case "$1" in
        */leapedge | */leapedge.service | */"$UUID" | */leapedge.nuevo) rm -rf -- "$1" ;;
        *) salir "No borro $1: no es una ruta de LeapEdge." ;;
    esac
}

echo "LeapEdge: desinstalación"
[ "$(id -u)" -ne 0 ] || salir "No lo ejecutes como administrador (root): hazlo con tu usuario normal."
[ -n "$HOME" ] || salir "No hay HOME definido."

echo
echo "Voy a quitar:"
dato "el servicio  $UNIDAD"
dato "la extensión $EXT"
dato "el programa  $BIN"
echo "No voy a tocar:"
if [ "$borrar_config" = si ]; then
    dato "(se borrará tu configuración en $CARPETA_CONFIG, porque lo has pedido)"
else
    dato "tu configuración en $CARPETA_CONFIG (usa --borrar-config para quitarla)"
fi
if [ "$quitar_regla" = si ]; then
    dato "(se quitará la regla $REGLA con sudo, porque lo has pedido)"
else
    dato "la regla de acceso al ratón $REGLA (usa --quitar-regla-udev para quitarla)"
fi
preguntar "¿Continúo?" || salir "Cancelado, no se ha cambiado nada."

echo
if systemctl --user show-environment > /dev/null 2>&1; then
    systemctl --user disable --now leapedge.service > /dev/null 2>&1 || true
    if conocida; then
        gnome-extensions disable "$UUID" > /dev/null 2>&1 || true
    fi
else
    dato "AVISO: systemd de usuario no responde; solo se borrarán los ficheros."
fi
if [ -e "$UNIDAD" ] || [ -L "$UNIDAD" ]; then borrar "$UNIDAD"; dato "Servicio quitado."; fi
systemctl --user daemon-reload > /dev/null 2>&1 || true
if [ -e "$EXT" ] || [ -L "$EXT" ]; then borrar "$EXT"; dato "Extensión quitada (desaparece del todo al cerrar sesión)."; fi
if [ -e "$BIN" ] || [ -L "$BIN" ]; then rm -f -- "$BIN"; dato "Programa quitado."; fi
rm -f -- "$BIN.nuevo"

if [ "$borrar_config" = si ] && [ -e "$CARPETA_CONFIG" ]; then
    if preguntar "¿Borro de verdad tu configuración ($CARPETA_CONFIG)? No se puede deshacer."; then
        borrar "$CARPETA_CONFIG"
        dato "Configuración borrada."
    else
        dato "Configuración conservada."
    fi
fi

if [ "$quitar_regla" = si ] && [ -e "$REGLA" ]; then
    if preguntar "¿Quito la regla $REGLA con sudo?"; then
        if sudo rm -f -- "$REGLA" && sudo udevadm control --reload; then
            dato "Regla quitada."
        else
            dato "AVISO: no se pudo quitar la regla (¿contraseña incorrecta o cancelado?)."
        fi
    else
        dato "Regla conservada."
    fi
fi

echo
echo "Listo. Cierra sesión para que GNOME deje de cargar la extensión."
