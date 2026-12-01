// Package config reads LeapEdge's small settings file: one "key = value" per
// line, "#" starts a comment. It is strict: an unknown key or a value out of
// range is an error that names the line.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/txape10/leapedge/internal/edge"
)

const maxFileSize = 64 << 10

// Config holds the validated settings.
type Config struct {
	MyChannel int // Easy-Switch channel (1-3) of this computer
	// Edges[side] is the channel that side leads to, or 0 for nothing.
	Edges        [edge.NumSides]int
	Trigger      string // "dwell" or "key"
	Dwell        time.Duration
	Key          string // ctrl, shift, alt or super; only used by trigger = key
	Cooldown     time.Duration
	CornerMargin int
	Log          string // "normal" or "diagnostic"
}

// Default returns the settings of a computer with no file: the timings are the
// defaults and nothing is configured (see Ready).
func Default() Config {
	return Config{
		Trigger:      "dwell",
		Dwell:        350 * time.Millisecond,
		Key:          "ctrl",
		Cooldown:     1500 * time.Millisecond,
		CornerMargin: 40,
		Log:          "normal",
	}
}

// Ready reports whether there is something to do: the channel of this computer
// is known and at least one edge leads somewhere.
func (c Config) Ready() bool { return c.MyChannel != 0 && c.Mapped() != 0 }

// Channels is the part of the settings that the menu of the extension changes.
type Channels struct {
	My    int                // 1-3
	Edges [edge.NumSides]int // 0 = nothing, 1-3 = channel
}

// Channels returns the channel settings.
func (c Config) Channels() Channels { return Channels{My: c.MyChannel, Edges: c.Edges} }

// Validate checks ranges and that no edge leads to the channel of this computer.
func (ch Channels) Validate() error {
	if ch.My < 1 || ch.My > 3 {
		return errors.New("el canal de este equipo debe estar entre 1 y 3")
	}
	for side := edge.Left; side < edge.NumSides; side++ {
		v := ch.Edges[side]
		if v < 0 || v > 3 {
			return fmt.Errorf("el canal de edge.%s debe estar entre 0 y 3", side)
		}
		if v == ch.My {
			return fmt.Errorf("edge.%s no puede llevar al canal de este equipo", side)
		}
	}
	return nil
}

// Apply returns c with the channel settings replaced.
func (c Config) Apply(ch Channels) Config {
	c.MyChannel, c.Edges = ch.My, ch.Edges
	return c
}

// Mapped returns the sides that lead to another channel.
func (c Config) Mapped() edge.Sides {
	var s edge.Sides
	for side := edge.Left; side < edge.NumSides; side++ {
		if c.Edges[side] != 0 {
			s |= side.Bit()
		}
	}
	return s
}

// Parse reads and validates a settings file.
func Parse(r io.Reader) (Config, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxFileSize+1))
	if err != nil {
		return Config{}, err
	}
	if len(data) > maxFileSize {
		return Config{}, fmt.Errorf("el fichero de configuración supera %d bytes", maxFileSize)
	}

	// Notepad on older Windows saves UTF-8 with a byte order mark.
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if bytes.IndexByte(data, 0) >= 0 {
		return Config{}, errors.New("el fichero parece estar en UTF-16: guárdalo como UTF-8 (texto sin formato)")
	}

	c := Default()
	seen := map[string]bool{}
	for i, line := range strings.Split(string(data), "\n") {
		n := i + 1
		if cut, _, ok := strings.Cut(line, "#"); ok {
			line = cut
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		key, val = strings.TrimSpace(key), strings.TrimSpace(val)
		if !ok || key == "" || val == "" {
			return Config{}, fmt.Errorf("línea %d: se esperaba «clave = valor»", n)
		}
		if seen[key] {
			return Config{}, fmt.Errorf("línea %d: la clave %q está repetida", n, key)
		}
		seen[key] = true
		if err := c.set(key, val); err != nil {
			return Config{}, fmt.Errorf("línea %d: %w", n, err)
		}
	}

	// A file without my_channel or without any edge is not an error: it means
	// "not configured yet" (see Ready), so the menu of the extension can fill it in.
	if !seen["my_channel"] && c.Mapped() != 0 {
		return Config{}, errors.New("falta my_channel (el canal Easy-Switch de este equipo, 1 a 3)")
	}
	for side := edge.Left; side < edge.NumSides; side++ {
		if c.Edges[side] != 0 && c.Edges[side] == c.MyChannel {
			return Config{}, fmt.Errorf("edge.%s lleva al canal %d, que es el de este equipo (my_channel)", side, c.MyChannel)
		}
	}
	return c, nil
}

var edgeKeys = map[string]edge.Side{"edge.left": edge.Left, "edge.right": edge.Right, "edge.top": edge.Top, "edge.bottom": edge.Bottom}

func (c *Config) set(key, val string) error {
	switch key {
	case "my_channel":
		return intIn(&c.MyChannel, key, val, 1, 3)
	case "edge.left", "edge.right", "edge.top", "edge.bottom":
		side := edgeKeys[key]
		if strings.EqualFold(val, "none") {
			c.Edges[side] = 0
			return nil
		}
		return intIn(&c.Edges[side], key, val, 1, 3)
	case "trigger":
		return oneOf(&c.Trigger, key, val, "dwell", "key")
	case "dwell_ms":
		var ms int
		err := intIn(&ms, key, val, 150, 2000)
		c.Dwell = time.Duration(ms) * time.Millisecond
		return err
	case "key":
		return oneOf(&c.Key, key, val, "ctrl", "shift", "alt", "super")
	case "cooldown_ms":
		var ms int
		err := intIn(&ms, key, val, 300, 10000)
		c.Cooldown = time.Duration(ms) * time.Millisecond
		return err
	case "corner_margin_px":
		return intIn(&c.CornerMargin, key, val, 0, 500)
	case "log":
		return oneOf(&c.Log, key, val, "normal", "diagnostic")
	}
	return fmt.Errorf("clave desconocida %q (las claves van en minúsculas)", key)
}

func intIn(dst *int, key, val string, lo, hi int) error {
	n, err := strconv.Atoi(val)
	if err != nil || n < lo || n > hi {
		return fmt.Errorf("%s debe ser un número entre %d y %d (has puesto %q)", key, lo, hi, val)
	}
	*dst = n
	return nil
}

func oneOf(dst *string, key, val string, options ...string) error {
	for _, o := range options {
		if strings.EqualFold(val, o) {
			*dst = o
			return nil
		}
	}
	return fmt.Errorf("%s debe ser uno de: %s (has puesto %q)", key, strings.Join(options, ", "), val)
}
