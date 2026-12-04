package main

import (
	"errors"
	"flag"
	"io"
)

const trayUsage = "uso: leapedgew [-config ruta]\nSin argumentos pone el icono en la bandeja, con el salto desactivado."

// parseTrayArgs reads the arguments of leapedgew.exe: only -config.
func parseTrayArgs(args []string) (configPath string, err error) {
	fs := flag.NewFlagSet("leapedgew", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	path := fs.String("config", "", configHelp)
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return "", errors.New(trayUsage)
	}
	return *path, nil
}
