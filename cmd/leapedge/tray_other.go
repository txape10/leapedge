//go:build !windows

package main

import (
	"fmt"
	"os"
)

func runTray([]string) int {
	fmt.Fprintln(os.Stderr, "la versión de bandeja solo existe en Windows")
	return 2
}
