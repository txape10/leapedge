# LeapEdge

[Español](README.es.md)

Move one Logitech mouse between two computers by pushing the pointer against a
screen edge, like Logitech Flow, but **without any network between the
computers**. LeapEdge watches the pointer on the computer you are using and,
when it rests on a configured edge, tells the mouse to switch to another
Easy-Switch channel over Bluetooth (HID++ 2.0). The other computer simply starts
receiving the mouse.

> **Status: early. Linux (GNOME) works. On Windows a tray icon with channel
> menus and a console version work; there is no installer yet.**

## What works today

- Tested with a **Logitech MX Master 3S** over **Bluetooth** on Ubuntu 26.04,
  GNOME Shell 50, Wayland, amd64. Other HID++ 2.0 mice with the Easy-Switch
  feature may work; that has not been verified.
- Also tested on Windows 11 (amd64, two monitors with different scaling): a
  tray icon (`leapedgew.exe`) with an on/off switch and the same channel menus,
  blue when on and gray when off, and a console version
  (`leapedge.exe -servicio`). It does not jump while the screen is locked, and
  locking turns the tray switch off.
- Automatic jump when the pointer rests on an edge (350 ms by default). No key
  needed. Dragging with a button pressed never jumps. Corners never jump.
- A panel icon in GNOME with an on/off switch and menus to choose the channel of
  this computer and where each edge leads.
- A systemd user service that starts with your session, and an installer.

## What it does not do

- The cursor does **not** continue across computers: each computer shows it where
  it was last. That would need a network link between them.
- It cannot know whether the other computer is on. If you jump to a computer
  that is off or does not have the mouse paired on that channel, press the
  Easy-Switch button under the mouse to come back. The on/off switch exists for
  this.
- macOS, the Bolt/Unifying receiver, KDE and other desktops: not yet. On
  Windows there is no installer yet.
  Under Wayland a normal program cannot read the pointer, so each desktop needs
  its own small piece (here, a GNOME Shell extension).

## Install (Linux, GNOME)

You need the `leapedge` binary (build it with `go build -o bin/leapedge ./cmd/leapedge`,
Go 1.26) and this folder.

```bash
./install.sh
```

It asks before doing anything, installs for your user only, and asks for `sudo`
once, only for a udev rule (see Security). The first time, GNOME does not know
the extension yet: **log out and back in, then run `./install.sh` again**; the
second run only enables it.

Then open the mouse icon in the top bar, turn on **Automatic jump** and choose
the channels. Each click closes the menu, so each change is one opening.

Uninstall with `./uninstall.sh`. It keeps your configuration and the udev rule
unless you add `--borrar-config` and/or `--quitar-regla-udev`.

## Windows (preview)

Build both programs (Go 1.26, from Linux or Windows):

```bash
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o bin/leapedge.exe ./cmd/leapedge
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui -X main.flavor=tray" -o bin/leapedgew.exe ./cmd/leapedge
```

Open `leapedgew.exe`: an icon appears next to the clock (it may be hidden
under the `^` arrow), with the jump **off**. The first time it says it needs
configuring: click it, choose the channel of this computer (**Este equipo**)
and where each edge leads (**Borde izquierdo**, **derecho**, **superior**,
**inferior**). Then choose **Saltar de equipo** to turn the jump on; **Salir**
quits. Locking the screen turns it off again. `leapedge.exe -servicio` is the
same without icon or menus, always on, in a console window; it needs the
channels already written in the file (see Configuration). Only one of the two
runs at a time. The log is
`%LOCALAPPDATA%\leapedge\leapedge.log`. To start it with Windows, put a
shortcut to `leapedgew.exe` in `shell:startup`.

## Configuration

Normally the menu does it. The file is `~/.config/leapedge/config.txt` on Linux
and `%APPDATA%\leapedge\config.txt` on Windows, one `key = value` per line, `#`
starts a comment:

```
my_channel = 3      # Easy-Switch channel of THIS computer (1-3)
edge.left = 1       # channel the left edge leads to (1-3, or none)
```

Other keys: `edge.right`, `edge.top`, `edge.bottom`, `dwell_ms` (150-2000,
default 350), `cooldown_ms` (300-10000, default 1500), `corner_margin_px`
(0-500, default 40), `log` (`normal` or `diagnostic`). Timings changed by hand
need a restart (`systemctl --user restart leapedge`; on Windows quit and open
it again). Without a file the GNOME service and the Windows tray start and wait
for you to choose channels in the menu.

Other commands: `leapedge -diagnostico` (asks the mouse where its channel
feature is; changes nothing) and `leapedge -canal N` (switch the channel once,
asks for confirmation).

## Security

- The udev rule (`SUBSYSTEM=="hidraw", KERNELS=="0005:046D:*", TAG+="uaccess"`)
  lets your user talk to Logitech Bluetooth devices while you are logged in at
  the machine. Without it the program cannot open the mouse.
- The extension talks to the program through a Unix socket in a private
  directory (`$XDG_RUNTIME_DIR/leapedge`, mode 0700). It sends only pointer
  position and mouse buttons, never keys. The program checks that the peer is
  your user's `/usr/bin/gnome-shell`; this is defence in depth, not
  authentication: any process of your user can already edit your configuration
  or open the mouse.
- No network access at all. The service unit restricts itself to local sockets.

## Development

```bash
go test -race ./...                              # Go tests
gjs -m gnome-extension/test/protocol_test.js     # extension protocol against shared golden files
packaging/test-instaladores.sh                   # installer tests (fake HOME, simulated commands)
```

Go standard library only, no cgo. Layout: `internal/hidpp` (HID++ protocol),
`internal/hid` (hidraw on Linux, HID API on Windows), `internal/edge` (edge
detector), `internal/config`, `internal/source` (socket and protocol with the
extension; pointer polling on Windows), `internal/service` (the loop),
`internal/switcher` (channel switch), `internal/winsys` (loads Windows system
DLLs), `internal/logfile` (rotating log file for Windows), `internal/tray` (Windows
notification-area icon), `gnome-extension/`, `packaging/`, `tools/mkicon` (draws
the Windows icons; run with `go generate ./internal/tray`), `assets/` (icon
sources in SVG).

## Credits and license

Inspired by [CleverSwitch](https://github.com/MikalaiBarysevich/CleverSwitch)
and [Solaar](https://github.com/pwr-Solaar/Solaar). No code from either project
is used in LeapEdge. See `CREDITS.md`.

[MIT](LICENSE)
