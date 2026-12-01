#!/usr/bin/env bash
# Prueba install.sh y uninstall.sh sin tocar el sistema: HOME de mentira y
# comandos falsos (systemctl, gnome-shell, gnome-extensions, gsettings, sudo,
# udevadm) que solo apuntan lo que se les pide. Uso: packaging/test-instaladores.sh
set -uo pipefail
RAIZ=$(dirname "$(dirname "$(readlink -f "$0")")")
T=$(mktemp -d) || exit 1
[ -n "$T" ] && [ -d "$T" ] || exit 1
CREADO_BIN=no
RAIZ_BIN="$RAIZ/bin/leapedge"
limpia() {
    rm -rf "${T:?}"
    if [ "$CREADO_BIN" = si ]; then rm -f "$RAIZ_BIN"; rmdir "$RAIZ/bin" 2> /dev/null; fi
}
trap limpia EXIT
fallos=0
ok() { printf 'ok    %s\n' "$1"; }
mal() { printf 'FALLO %s\n' "$1"; fallos=$((fallos + 1)); }
comprueba() { if eval "$2"; then ok "$1"; else mal "$1"; fi; }

mkdir -p "$T/fake" "$T/run"
cat > "$T/fake/systemctl" <<'F'
#!/usr/bin/env bash
echo "systemctl $*" >> "$FAKE_LOG"
case "$*" in *is-active*) [ -e "$FAKE_DIR/activo" ] && exit 0 || exit 3 ;; esac
exit 0
F
cat > "$T/fake/gnome-shell" <<'F'
#!/usr/bin/env bash
echo "GNOME Shell ${FAKE_GNOME:-50.1}"
F
cat > "$T/fake/gnome-extensions" <<'F'
#!/usr/bin/env bash
echo "gnome-extensions $*" >> "$FAKE_LOG"
case "$1" in list) [ -e "$FAKE_DIR/conocida" ] && echo "leapedge@txape10.github.io" ;; esac
exit 0
F
cat > "$T/fake/gsettings" <<'F'
#!/usr/bin/env bash
echo false
F
cat > "$T/fake/udevadm" <<'F'
#!/usr/bin/env bash
echo "udevadm $*" >> "$FAKE_LOG"
F
cat > "$T/fake/sudo" <<'F'
#!/usr/bin/env bash
echo "sudo $*" >> "$FAKE_LOG"
[ -z "${FAKE_SUDO_FAIL:-}" ] || exit 1
exec "$@"
F
chmod +x "$T"/fake/*

ejecuta() { # ejecuta SCRIPT RESPUESTAS [args...]
    local script=$1 resp=$2
    shift 2
    printf '%b' "$resp" | env HOME="$T/home" XDG_DATA_HOME= XDG_CONFIG_HOME= XDG_RUNTIME_DIR="$T/run" XDG_SESSION_TYPE=wayland \
        PATH="$T/fake:$PATH" FAKE_LOG="$T/log" FAKE_DIR="$T" LEAPEDGE_PRUEBAS="${PRUEBAS:-1}" \
        LEAPEDGE_UDEV_RULE="$T/regla/70-leapedge.rules" "$RAIZ/$script" "$@" > "$T/salida" 2>&1
    ESTADO=$?
}
reinicia() { rm -rf "${T:?}/home" "${T:?}/regla" "${T:?}/log" "${T:?}/conocida" "${T:?}/activo"; mkdir -p "$T/home" "$T/regla"; : > "$T/log"; }
BIN="$T/home/.local/bin/leapedge"
EXT="$T/home/.local/share/gnome-shell/extensions/leapedge@txape10.github.io"
UNI="$T/home/.config/systemd/user/leapedge.service"
REG="$T/regla/70-leapedge.rules"
CFG="$T/home/.config/leapedge/config.txt"

# el binario de la prueba: uno cualquiera ejecutable si no se ha compilado
if [ ! -x "$RAIZ/bin/leapedge" ]; then
    mkdir -p "$RAIZ/bin"
    printf '#!/bin/sh\nexit 0\n' > "$RAIZ/bin/leapedge"
    chmod +x "$RAIZ/bin/leapedge"
    CREADO_BIN=si
fi

echo "== instalación limpia"
reinicia
ejecuta install.sh 's\ns\n'
comprueba "termina bien" '[ "$ESTADO" -eq 0 ]'
comprueba "instala el programa" '[ -x "$BIN" ]'
comprueba "instala la extensión" '[ -f "$EXT/extension.js" ]'
comprueba "instala la unidad" '[ -f "$UNI" ]'
comprueba "instala la regla con sudo" 'cmp -s "$RAIZ/packaging/70-leapedge.rules" "$REG" && grep -q "^sudo install" "$T/log"'
comprueba "no crea configuración" '[ ! -e "$CFG" ]'
comprueba "habilita y arranca el servicio" 'grep -q "enable leapedge.service" "$T/log" && grep -q "restart leapedge.service" "$T/log"'
comprueba "primera vez: pide cerrar sesión" 'grep -q "cierra sesión" "$T/salida"'
comprueba "no activa una extensión que GNOME no conoce" '! grep -q "gnome-extensions enable" "$T/log"'

echo "== segunda ejecución, con la extensión ya conocida"
: > "$T/log"; touch "$T/conocida"
ejecuta install.sh 's\n'
comprueba "termina bien" '[ "$ESTADO" -eq 0 ]'
comprueba "no pide sudo otra vez" '! grep -q "^sudo" "$T/log" && grep -q "Ya está instalada" "$T/salida"'
comprueba "dice que no hay cambios" 'grep -q "Sin cambios: ya estaba instalado" "$T/salida"'
comprueba "activa la extensión" 'grep -q "gnome-extensions enable leapedge@txape10.github.io" "$T/log"'
comprueba "ya no pide cerrar sesión" '! grep -q "cierra sesión y vuelve" "$T/salida"'

echo "== configuración existente"
reinicia
mkdir -p "$(dirname "$CFG")"
printf 'my_channel = 3  # mio\nedge.left = 1\n' > "$CFG"
antes=$(sha256sum "$CFG")
ejecuta install.sh 's\nn\n'
comprueba "no toca la configuración" '[ "$antes" = "$(sha256sum "$CFG")" ] && grep -q "Mantengo tu configuración" "$T/salida"'
comprueba "responder no a la regla no la instala y avisa" '[ ! -e "$REG" ] && grep -q "Sin la regla" "$T/salida"'

echo "== sin terminal ni modo de pruebas: se niega"
reinicia
PRUEBAS=0 ejecuta install.sh ''
comprueba "install.sh se niega y no copia nada" '[ "$ESTADO" -ne 0 ] && grep -q "terminal" "$T/salida" && [ ! -e "$BIN" ] && ! grep -q "^sudo" "$T/log"'
PRUEBAS=0 ejecuta uninstall.sh ''
comprueba "uninstall.sh se niega" '[ "$ESTADO" -ne 0 ] && grep -q "terminal" "$T/salida"'

echo "== sudo falla o se rechaza"
reinicia
FAKE_SUDO_FAIL=1 ejecuta install.sh 's\ns\n'
comprueba "avisa y termina igualmente" '[ "$ESTADO" -eq 0 ] && grep -q "No se pudo instalar la regla" "$T/salida" && grep -q "Listo" "$T/salida"'
reinicia
ejecuta install.sh 's\nn\n'
comprueba "responder no no llama a sudo" '! grep -q "^sudo" "$T/log"'

echo "== actualizar una extensión distinta"
reinicia
ejecuta install.sh 's\nn\n'
echo "// viejo" >> "$EXT/extension.js"
ejecuta install.sh 's\nn\n'
comprueba "la reemplaza, avisa y no deja restos" 'cmp -s "$RAIZ/gnome-extension/leapedge@txape10.github.io/extension.js" "$EXT/extension.js" && grep -q "sigue usando la versión anterior" "$T/salida" && [ ! -e "$EXT.nuevo" ] && [ ! -e "$EXT.viejo" ]'

echo "== respuestas negativas"
reinicia
ejecuta install.sh 'n\n'
comprueba "no continuar no copia nada" '[ "$ESTADO" -ne 0 ] && [ ! -e "$BIN" ] && [ ! -e "$EXT" ] && [ ! -e "$UNI" ]'

echo "== GNOME de otra versión"
reinicia
FAKE_GNOME=48.2 ejecuta install.sh 'n\n'
comprueba "avisa y no instala si dices no" 'grep -q "versión 48" "$T/salida" && [ ! -e "$EXT" ]'
reinicia
FAKE_GNOME=48.2 ejecuta install.sh 's\ns\nn\n'
comprueba "si dices sí, instala pero no edita metadata.json" 'cmp -s "$RAIZ/gnome-extension/leapedge@txape10.github.io/metadata.json" "$EXT/metadata.json"'

echo "== servicio en marcha se para antes de copiar"
reinicia
touch "$T/activo"
ejecuta install.sh 's\nn\n'
comprueba "para el servicio" 'grep -q "stop leapedge.service" "$T/log"'
rm -f "$T/activo"

echo "== desinstalación por defecto"
reinicia
mkdir -p "$(dirname "$CFG")"
echo 'my_channel = 3' > "$CFG"
ejecuta install.sh 's\ns\n'
ejecuta uninstall.sh 's\n'
comprueba "quita programa, extensión y unidad" '[ ! -e "$BIN" ] && [ ! -e "$EXT" ] && [ ! -e "$UNI" ]'
comprueba "conserva la configuración y la regla" '[ -f "$CFG" ] && [ -f "$REG" ]'
ejecuta uninstall.sh 's\n'
comprueba "segunda desinstalación sin error" '[ "$ESTADO" -eq 0 ]'
ejecuta uninstall.sh 'n\n'
comprueba "responder no no cambia nada" '[ "$ESTADO" -ne 0 ]'

echo "== desinstalar con opciones"
reinicia
mkdir -p "$(dirname "$CFG")"
echo 'my_channel = 3' > "$CFG"
ejecuta install.sh 's\ns\n'
ejecuta uninstall.sh 's\nn\nn\n' --borrar-config --quitar-regla-udev
comprueba "si respondes no a las preguntas extra se conservan" '[ -f "$CFG" ] && [ -f "$REG" ]'
ejecuta uninstall.sh 's\ns\ns\n' --borrar-config --quitar-regla-udev
comprueba "con sí se borran" '[ ! -e "$CFG" ] && [ ! -e "$REG" ] && grep -q "^sudo rm" "$T/log"'
ejecuta uninstall.sh 's\n' --opcion-rara
comprueba "opción desconocida" '[ "$ESTADO" -eq 2 ]'

echo
if [ "$fallos" -eq 0 ]; then echo "Todo bien."; else echo "$fallos fallos."; exit 1; fi
