// Prueba de protocol.js con gjs:  gjs -m gnome-extension/test/protocol_test.js
// Compara lo que genera con internal/source/testdata/extension_session_v2.txt,
// el mismo fichero que pasa el test de Go por el analizador del programa.
import Gio from 'gi://Gio';
import System from 'system';
import * as P from '../leapedge@txape10.github.io/protocol.js';

let failed = 0;
function eq(got, want, what) {
    if (got !== want) {
        failed++;
        printerr(`FALLO ${what}: obtenido ${JSON.stringify(got)}, esperado ${JSON.stringify(want)}`);
    }
}

const root = Gio.File.new_for_uri(import.meta.url).get_parent().get_parent().get_parent();
const [, bytes] = root.resolve_relative_path('internal/source/testdata/extension_session_v2.txt').load_contents(null);
const golden = new TextDecoder().decode(bytes);

const mon = (x, y, width, height) => ({x, y, width, height});
const session =
    P.formatHello() +
    P.formatMonitors([mon(0, 0, 1920, 1080), mon(1920, 0, 2560, 1440)]) +
    P.formatPointer(100, 200, 0) +
    P.formatPointer(1919, 1079, 1) +
    P.formatSet(3, [1, 0, 0, 0]) +
    P.formatSet(2, [0, 1, 3, 0]) +
    P.formatMonitors([mon(-1920, 0, 1920, 1080)]) +
    P.formatPointer(5, 5, 0);
eq(session, golden, 'sesión de referencia');

eq(P.formatPointer(100.4, 200.5, 0), 'p 100 201 0\n', 'redondeo');
eq(P.formatPointer(-0.2, 0, 0), 'p 0 0 0\n', 'cero negativo');
eq(P.formatPointer(70000, 0, 0), null, 'x fuera de rango');
eq(P.formatPointer(NaN, 0, 0), null, 'NaN');
eq(P.formatPointer(0, 0, 32), null, 'botones fuera de rango');
eq(P.formatPointer(0, 0, -1), null, 'botones negativos');
eq(P.formatMonitors([]), null, 'sin monitores');
eq(P.formatMonitors(Array.from({length: 9}, () => mon(0, 0, 10, 10))), null, 'más de 8 monitores');
eq(P.formatMonitors([mon(0, 0, 0, 10)]), null, 'ancho 0');
eq(P.formatMonitors([mon(0, 0, 10.4, 10.4)]), 'mon 1 0,0,10,10\n', 'tamaño fraccionario');
// formatSet
eq(P.formatSet(3, [1, 0, 0, 0]), 'set 3 1 0 0 0\n', 'set normal');
eq(P.formatSet(3, [3, 0, 0, 0]), null, 'borde igual al canal propio');
eq(P.formatSet(0, [1, 0, 0, 0]), null, 'canal propio 0');
eq(P.formatSet(4, [1, 0, 0, 0]), null, 'canal propio 4');
eq(P.formatSet(3, [4, 0, 0, 0]), null, 'borde 4');
eq(P.formatSet(3, [1, 0, 0]), null, 'faltan bordes');
eq(P.formatSet(3, [1.5, 0, 0, 0]), null, 'borde fraccionario');

// lo que llega del programa: mismo fichero que comprueba Go
const [, pbytes] = root.resolve_relative_path('internal/source/testdata/program_session.txt').load_contents(null);
const split = new P.LineSplitter();
const got = split.push(pbytes).map(P.parseServer).map(m => JSON.stringify(m));
eq(got.join('|'), [
    '{"kind":"cfg","my":0,"edges":[0,0,0,0]}', '{"kind":"cfg","my":3,"edges":[1,0,0,0]}',
    '{"kind":"err","code":"invalid"}', '{"kind":"err","code":"busy"}',
    '{"kind":"err","code":"changed"}', '{"kind":"err","code":"save"}',
].join('|'), 'sesión del programa');
for (const bad of ['', 'cfg', 'cfg 3 1 0 0', 'cfg 3 1 0 0 0 0', 'cfg 4 0 0 0 0', 'cfg 3 -1 0 0 0', 'cfg 03 0 0 0 0',
    'cfg  3 0 0 0 0', 'err', 'err boom', 'err busy x', 'hello 2', 'CFG 3 1 0 0 0', 'err Busy'])
    eq(P.parseServer(bad), null, `parseServer rechaza «${bad}»`);

// LineSplitter
const enc = s => new TextEncoder().encode(s);
const sp = new P.LineSplitter();
eq(JSON.stringify(sp.push(enc('cfg 3 1'))), '[]', 'línea a medias');
eq(JSON.stringify(sp.push(enc(' 0 0 0\nerr b'))), '["cfg 3 1 0 0 0"]', 'línea partida entre dos push');
eq(JSON.stringify(sp.push(enc('usy\n'))), '["err busy"]', 'segunda mitad');
eq(new P.LineSplitter().push(enc('x'.repeat(255))) !== null, true, '255 bytes sin salto aún caben');
eq(new P.LineSplitter().push(enc('x'.repeat(256))), null, '256 bytes sin salto');
eq(new P.LineSplitter().push(Uint8Array.of(0x61, 0x00)), null, 'byte 0');
eq(new P.LineSplitter().push(Uint8Array.of(0x61, 0x0D, 0x0A)), null, 'retorno de carro');
eq(new P.LineSplitter().push(Uint8Array.of(0xC3, 0xA9)), null, 'no ASCII');

const eight = Array.from({length: 8}, () => mon(-65535, -65535, 65535, 65535));
eq(P.formatMonitors(eight) !== null && P.formatMonitors(eight).length < P.MAX_LINE, true, 'ocho monitores caben');

if (failed > 0) {
    printerr(`${failed} fallos`);
    System.exit(1);
}
print('protocol.js: todo bien');
