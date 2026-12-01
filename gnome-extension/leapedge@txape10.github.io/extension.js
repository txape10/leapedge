// LeapEdge: envía al programa la posición del cursor y los monitores por un
// socket Unix. Solo funciona con el interruptor activado; desactivado, el
// socket está cerrado y el programa no puede saltar. Nunca envía teclas.
import Gio from 'gi://Gio';
import GLib from 'gi://GLib';
import GObject from 'gi://GObject';
import Clutter from 'gi://Clutter';
import St from 'gi://St';

import {Extension} from 'resource:///org/gnome/shell/extensions/extension.js';
import * as Main from 'resource:///org/gnome/shell/ui/main.js';
import * as PanelMenu from 'resource:///org/gnome/shell/ui/panelMenu.js';
import * as PopupMenu from 'resource:///org/gnome/shell/ui/popupMenu.js';

import * as Protocol from './protocol.js';

const POLL_MS = 50;
const RETRY_S = 2;
const MAX_RATE = 20; // líneas por segundo que acepta de un programa
const BUTTON_MASKS = [
    Clutter.ModifierType.BUTTON1_MASK, Clutter.ModifierType.BUTTON2_MASK,
    Clutter.ModifierType.BUTTON3_MASK, Clutter.ModifierType.BUTTON4_MASK,
    Clutter.ModifierType.BUTTON5_MASK,
];

// Conexión con el programa. Todo es asíncrono: nunca bloquea el Shell.
class Link {
    constructor(onState) {
        this._onState = onState; // 'esperando' | 'conectado', solo cuando cambia
        this._state = null;
        this._encoder = new TextEncoder();
        this._cancel = null;
        this._conn = null;
        this._retryId = 0;
        this._writing = false;
        this._queue = [];   // líneas de control, en orden
        this._pointer = null; // última línea 'p', solo se envía la más reciente
        this.onConnected = null;
        this.onMessage = null; // recibe {kind:'cfg'|'err', ...} del programa
    }

    _setState(state) {
        if (state === this._state)
            return;
        this._state = state;
        this._onState(state);
    }

    get connected() {
        return this._conn !== null;
    }

    start() {
        if (this._cancel)
            return;
        this._cancel = new Gio.Cancellable();
        this._setState('esperando');
        this._connect();
    }

    stop() {
        const was = this._cancel !== null;
        this._drop();
        if (this._cancel) {
            this._cancel.cancel();
            this._cancel = null;
        }
        if (this._retryId) {
            GLib.source_remove(this._retryId);
            this._retryId = 0;
        }
        this._state = null;
        return was;
    }

    sendControl(line) {
        if (!this._conn)
            return;
        this._queue.push(line);
        this._pump();
    }

    sendPointer(line) {
        if (!this._conn)
            return;
        this._pointer = line;
        this._pump();
    }

    _connect() {
        const cancel = this._cancel;
        const path = GLib.build_filenamev([GLib.get_user_runtime_dir(), 'leapedge', 'sock']);
        new Gio.SocketClient().connect_async(Gio.UnixSocketAddress.new(path), cancel, (client, res) => {
            let conn;
            try {
                conn = client.connect_finish(res);
            } catch (e) {
                if (cancel === this._cancel)
                    this._scheduleRetry();
                return;
            }
            if (cancel !== this._cancel) { // se paró mientras conectaba: no dejar el socket abierto
                conn.close_async(GLib.PRIORITY_DEFAULT, null, (c, r) => {
                    try {
                        c.close_finish(r);
                    } catch (e) {
                        // ya estaba cerrada
                    }
                });
                return;
            }
            this._conn = conn;
            this._setState('conectado');
            this._watch(conn, cancel);
            if (this.onConnected)
                this.onConnected();
        });
    }

    // Lee lo que manda el programa (solo 'cfg' y 'err', nunca de confianza). Una
    // lectura de 0 bytes es un cierre; cualquier cosa que rompa el protocolo, o
    // más de MAX_RATE líneas por segundo, también cierra.
    _watch(conn, cancel) {
        const splitter = new Protocol.LineSplitter();
        let windowStart = GLib.get_monotonic_time();
        let count = 0;
        const read = () => {
            conn.get_input_stream().read_bytes_async(Protocol.MAX_LINE, GLib.PRIORITY_DEFAULT, cancel, (stream, res) => {
                if (cancel !== this._cancel || conn !== this._conn)
                    return;
                let bytes;
                try {
                    bytes = stream.read_bytes_finish(res);
                } catch (e) {
                    this._lost();
                    return;
                }
                if (bytes.get_size() === 0) {
                    this._lost();
                    return;
                }
                const lines = splitter.push(bytes.get_data());
                if (lines === null) {
                    this._lost();
                    return;
                }
                const now = GLib.get_monotonic_time();
                if (now - windowStart >= 1000000) {
                    windowStart = now;
                    count = 0;
                }
                count += lines.length;
                if (count > MAX_RATE) {
                    this._lost();
                    return;
                }
                for (const line of lines) {
                    const msg = Protocol.parseServer(line);
                    if (msg === null) {
                        this._lost();
                        return;
                    }
                    if (this.onMessage)
                        this.onMessage(msg);
                    if (conn !== this._conn)
                        return;
                }
                read();
            });
        };
        read();
    }

    _lost() {
        this._drop();
        this._scheduleRetry();
    }

    _drop() {
        const conn = this._conn;
        if (!conn)
            return;
        this._conn = null;
        this._queue = [];
        this._pointer = null;
        this._writing = false;
        conn.close_async(GLib.PRIORITY_DEFAULT, null, (c, res) => {
            try {
                c.close_finish(res);
            } catch (e) {
                // ya estaba cerrada
            }
        });
        this._setState('esperando');
    }

    _scheduleRetry() {
        if (!this._cancel || this._retryId)
            return;
        this._setState('esperando');
        this._retryId = GLib.timeout_add_seconds(GLib.PRIORITY_DEFAULT, RETRY_S, () => {
            this._retryId = 0;
            if (this._cancel)
                this._connect();
            return GLib.SOURCE_REMOVE;
        });
    }

    _pump() {
        if (this._writing || !this._conn)
            return;
        let line = this._queue.shift();
        if (line === undefined) {
            line = this._pointer;
            this._pointer = null;
        }
        if (line === null || line === undefined)
            return;
        this._write(this._encoder.encode(line));
    }

    _write(bytes) {
        const conn = this._conn;
        const cancel = this._cancel;
        this._writing = true;
        conn.get_output_stream().write_bytes_async(GLib.Bytes.new(bytes), GLib.PRIORITY_DEFAULT, cancel, (stream, res) => {
            if (cancel !== this._cancel || conn !== this._conn)
                return;
            let n;
            try {
                n = stream.write_bytes_finish(res);
            } catch (e) {
                this._lost();
                return;
            }
            if (n < bytes.length) {
                this._write(bytes.slice(n)); // escritura parcial: sigue con el resto
                return;
            }
            this._writing = false;
            this._pump();
        });
    }
}

const SIDES = ['Borde izquierdo', 'Borde derecho', 'Borde superior', 'Borde inferior'];

const Indicator = GObject.registerClass(
class LeapEdgeIndicator extends PanelMenu.Button {
    _init(onPick) {
        super._init(0.0, 'LeapEdge');
        this._onPick = onPick; // (que, valor): que = 'my' o 0..3 (lado)
        this.add_child(new St.Icon({icon_name: 'input-mouse-symbolic', style_class: 'system-status-icon'}));
        this.switchItem = new PopupMenu.PopupSwitchMenuItem('Salto automático', false);
        this.menu.addMenuItem(this.switchItem);
        this.statusItem = new PopupMenu.PopupMenuItem('Desactivado', {reactive: false});
        this.menu.addMenuItem(this.statusItem);
        this.menu.addMenuItem(new PopupMenu.PopupSeparatorMenuItem());

        this._groups = []; // {sub, title, items: [{item, value}]}
        this._addGroup('my', 'Este equipo', [1, 2, 3], n => `Canal ${n}`);
        SIDES.forEach((title, i) => this._addGroup(i, title, [0, 1, 2, 3], n => (n === 0 ? 'Ninguno' : `Canal ${n}`)));
        this.showConfig(null);
    }

    _addGroup(que, title, values, label) {
        const sub = new PopupMenu.PopupSubMenuMenuItem(title);
        const items = values.map(value => {
            const item = new PopupMenu.PopupMenuItem(label(value));
            item.connect('activate', () => this._onPick(que, value));
            sub.menu.addMenuItem(item);
            return {item, value};
        });
        this.menu.addMenuItem(sub);
        this._groups.push({sub, que, title, items, label});
    }

    setStatus(text) {
        this.statusItem.label.text = text;
    }

    // cfg: {my, edges} o null (sin conexión): los submenús quedan en gris.
    showConfig(cfg) {
        for (const g of this._groups) {
            g.sub.setSensitive(cfg !== null);
            const current = cfg === null ? null : (g.que === 'my' ? cfg.my : cfg.edges[g.que]);
            g.sub.label.text = current === null ? g.title : `${g.title}: ${current === 0 ? 'ninguno' : 'canal ' + current}`;
            if (cfg !== null && g.que === 'my' && cfg.my === 0)
                g.sub.label.text = `${g.title}: sin configurar`;
            for (const {item, value} of g.items) {
                item.setOrnament(value === current ? PopupMenu.Ornament.DOT : PopupMenu.Ornament.NO_DOT);
                let blocked = false;
                if (cfg !== null) {
                    if (g.que === 'my')
                        blocked = cfg.edges.includes(value);
                    else
                        blocked = value !== 0 && value === cfg.my;
                }
                item.setSensitive(!blocked);
            }
        }
    }
});

const ERROR_TEXT = {
    invalid: 'Ese cambio no es válido.',
    busy: 'Demasiados cambios seguidos. Espera unos segundos.',
    changed: 'config.txt se ha editado a mano: se usan sus valores.',
    save: 'No se pudo guardar la configuración.',
};

export default class LeapEdgeExtension extends Extension {
    enable() {
        this._on = false;
        this._pollId = 0;
        this._last = null;
        this._link = new Link(state => this._linkState(state));
        this._link.onConnected = () => this._announce();
        this._link.onMessage = msg => this._onMessage(msg);
        this._cfg = null;
        this._indicator = new Indicator((que, value) => this._pick(que, value));
        this._toggledId = this._indicator.switchItem.connect('toggled', (_item, active) => this._setOn(active));
        this._monitorsId = Main.layoutManager.connect('monitors-changed', () => this._monitorsChanged());
        Main.panel.addToStatusArea(this.uuid, this._indicator);
    }

    disable() {
        this._on = false;
        if (this._monitorsId) {
            Main.layoutManager.disconnect(this._monitorsId);
            this._monitorsId = 0;
        }
        this._stopPolling();
        if (this._link) {
            this._link.onConnected = null;
            this._link.onMessage = null;
            this._link.stop();
            this._link = null;
        }
        if (this._indicator) {
            this._indicator.switchItem.disconnect(this._toggledId);
            this._indicator.destroy();
            this._indicator = null;
        }
        this._on = false;
    }

    _setOn(active) {
        if (active === this._on)
            return;
        if (active) {
            if (Protocol.formatMonitors(this._monitors()) === null) {
                Main.notify('LeapEdge', 'No se puede activar: hay más de 8 monitores o alguno tiene un tamaño no válido.');
                this._indicator.switchItem.setToggleState(false);
                return;
            }
            this._on = true;
            this._indicator.setStatus('Esperando al programa…');
            this._link.start();
            this._startPolling();
        } else {
            this._on = false;
            this._stopPolling();
            this._link.stop();
            this._setCfg(null);
            this._indicator.setStatus('Desactivado');
        }
    }

    _linkState(state) {
        if (!this._on)
            return;
        console.log(`LeapEdge: ${state}`);
        if (state !== 'conectado') {
            this._setCfg(null);
            this._indicator.setStatus('Esperando al programa…');
        } else {
            this._indicator.setStatus('Conectado');
        }
    }

    _setCfg(cfg) {
        this._cfg = cfg;
        if (!this._indicator)
            return;
        this._indicator.showConfig(cfg);
        if (cfg !== null && this._on) {
            const configured = cfg.my !== 0 && cfg.edges.some(e => e !== 0);
            this._indicator.setStatus(configured ? 'Conectado' : 'Conectado · Falta configurar');
        }
    }

    _onMessage(msg) {
        if (!this._on)
            return;
        if (msg.kind === 'cfg') {
            this._setCfg({my: msg.my, edges: msg.edges});
        } else if (msg.kind === 'err') {
            console.log(`LeapEdge: cambio rechazado (${msg.code})`);
            Main.notify('LeapEdge', ERROR_TEXT[msg.code]);
        }
    }

    // que: 'my' o el índice del lado (0 izquierdo, 1 derecho, 2 superior, 3 inferior)
    _pick(que, value) {
        if (!this._on || !this._cfg || !this._link.connected)
            return;
        let my = this._cfg.my;
        const edges = [...this._cfg.edges];
        if (que === 'my') {
            my = value;
        } else {
            edges[que] = value;
        }
        if (my === 0) {
            Main.notify('LeapEdge', 'Elige primero el canal de este equipo.');
            return;
        }
        const line = Protocol.formatSet(my, edges);
        if (line !== null)
            this._link.sendControl(line);
    }

    _monitors() {
        return Main.layoutManager.monitors;
    }

    _announce() {
        const mon = Protocol.formatMonitors(this._monitors());
        if (mon === null) {
            this._tooManyMonitors();
            return;
        }
        this._last = null; // fuerza enviar la posición actual
        this._link.sendControl(Protocol.formatHello());
        this._link.sendControl(mon);
    }

    _monitorsChanged() {
        if (!this._on || !this._link.connected)
            return;
        const mon = Protocol.formatMonitors(this._monitors());
        if (mon === null) {
            this._tooManyMonitors();
            return;
        }
        this._link.sendControl(mon);
    }

    _tooManyMonitors() {
        Main.notify('LeapEdge', 'Desactivado: hay más de 8 monitores o alguno tiene un tamaño no válido.');
        this._indicator.switchItem.setToggleState(false);
    }

    _startPolling() {
        this._pollId = GLib.timeout_add(GLib.PRIORITY_DEFAULT, POLL_MS, () => {
            this._poll();
            return GLib.SOURCE_CONTINUE;
        });
    }

    _stopPolling() {
        if (this._pollId) {
            GLib.source_remove(this._pollId);
            this._pollId = 0;
        }
        this._last = null;
    }

    _poll() {
        if (!this._link?.connected)
            return;
        const [x, y, mods] = global.get_pointer();
        let b = 0;
        BUTTON_MASKS.forEach((mask, i) => {
            if (mods & mask)
                b |= 1 << i;
        });
        const key = `${x},${y},${b}`;
        if (key === this._last)
            return;
        this._last = key;
        const line = Protocol.formatPointer(x, y, b);
        if (line !== null)
            this._link.sendPointer(line);
    }
}
