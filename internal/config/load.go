package config

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
)

// Load reads the settings file at path. A missing file is not an error: it
// gives Default(), which is not Ready. Reading follows links (a dotfile manager
// may keep the file elsewhere); only Save refuses them. Any other problem is
// returned like Parse does.
func Load(path string) (Config, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Config{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxFileSize {
		return Config{}, errors.New("el fichero de configuración no es un fichero normal o es demasiado grande")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	return Parse(bytes.NewReader(data))
}
