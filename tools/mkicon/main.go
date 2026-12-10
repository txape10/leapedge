// Command mkicon draws the LeapEdge icon (on: blue, off: gray) and writes it
// as .ico files, with the standard library only. Run it through go generate
// in internal/tray.
package main

import (
	"flag"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
)

func main() {
	out := flag.String("out", ".", "folder for icon_on.ico and icon_off.ico")
	flag.Parse()
	for name, c := range map[string]color.RGBA{"icon_on.ico": colorOn, "icon_off.ico": colorOff} {
		if err := os.WriteFile(filepath.Join(*out, name), encodeICO(c), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "mkicon:", err)
			os.Exit(1)
		}
	}
}
