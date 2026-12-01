// Mensajes de la extensión al programa (ASCII, una línea por mensaje, con \n).
// Módulo puro, sin dependencias de GNOME: se puede probar con gjs.
// Debe coincidir con internal/source/protocol.go (versión 2 del protocolo).

export const MAX_LINE = 256; // el programa rechaza líneas de 256 bytes o más sin el \n; aquí se exige < 256 con él
export const MAX_MONITORS = 8;
export const MAX_COORD = 65535;

function whole(n, lo, hi) {
    if (typeof n !== 'number' || !Number.isFinite(n))
        return null;
    const r = Math.round(n);
    return r >= lo && r <= hi ? r : null;
}

export function formatHello() {
    return 'hello 2\n';
}

// my: canal de este equipo (1-3). edges: [izquierdo, derecho, superior, inferior],
// cada uno 0 (ninguno) o 1-3, y ninguno igual a my. Devuelve null si no vale.
export function formatSet(my, edges) {
    if (!Number.isInteger(my) || my < 1 || my > 3 || !Array.isArray(edges) || edges.length !== 4)
        return null;
    for (const e of edges) {
        if (!Number.isInteger(e) || e < 0 || e > 3 || e === my)
            return null;
    }
    return `set ${my} ${edges.join(' ')}\n`;
}

const ERROR_CODES = ['invalid', 'busy', 'changed', 'save'];
const DIGIT = /^[0-3]$/;

// Lo que llega del programa no es de confianza: cualquier cosa que no sea
// exactamente 'cfg M L R T B' o 'err CODE' da null.
export function parseServer(line) {
    if (typeof line !== 'string')
        return null;
    const f = line.split(' ');
    if (f[0] === 'cfg' && f.length === 6 && f.slice(1).every(x => DIGIT.test(x))) {
        const n = f.slice(1).map(Number);
        return {kind: 'cfg', my: n[0], edges: n.slice(1)};
    }
    if (f[0] === 'err' && f.length === 2 && ERROR_CODES.includes(f[1]))
        return {kind: 'err', code: f[1]};
    return null;
}

// Parte lo recibido en líneas. push() devuelve las líneas completas, o null si
// el programa rompe el protocolo (línea de MAX_LINE bytes o más sin salto de
// línea, o un byte que no sea ASCII imprimible): hay que cerrar la conexión.
export class LineSplitter {
    constructor() {
        this._pending = '';
    }

    push(bytes) {
        const lines = [];
        for (const b of bytes) {
            if (b === 0x0A) {
                lines.push(this._pending);
                this._pending = '';
            } else if (b >= 0x20 && b <= 0x7E) {
                this._pending += String.fromCharCode(b);
                if (this._pending.length >= MAX_LINE)
                    return null;
            } else {
                return null;
            }
        }
        return lines;
    }
}

// monitors: [{x, y, width, height}]. Devuelve null si no se puede enviar
// (ninguno, más de 8, tamaño menor que 1 o fuera de rango).
export function formatMonitors(monitors) {
    if (!Array.isArray(monitors) || monitors.length < 1 || monitors.length > MAX_MONITORS)
        return null;
    const parts = [];
    for (const m of monitors) {
        const x = whole(m.x, -MAX_COORD, MAX_COORD);
        const y = whole(m.y, -MAX_COORD, MAX_COORD);
        const w = whole(m.width, 1, MAX_COORD);
        const h = whole(m.height, 1, MAX_COORD);
        if (x === null || y === null || w === null || h === null)
            return null;
        parts.push(`${x},${y},${w},${h}`);
    }
    const line = `mon ${parts.length} ${parts.join(' ')}\n`;
    return line.length < MAX_LINE ? line : null;
}

// b: máscara de botones del ratón, bit 0 = botón 1 ... bit 4 = botón 5.
// Devuelve null si la posición está fuera de rango (no se envía).
export function formatPointer(x, y, b) {
    const rx = whole(x, -MAX_COORD, MAX_COORD);
    const ry = whole(y, -MAX_COORD, MAX_COORD);
    const rb = whole(b, 0, 31);
    if (rx === null || ry === null || rb === null)
        return null;
    return `p ${rx} ${ry} ${rb}\n`;
}
