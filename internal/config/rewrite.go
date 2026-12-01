package config

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/txape10/leapedge/internal/edge"
)

const header = "# LeapEdge: configuración. Se puede editar a mano o desde el menú de la extensión.\n"

var channelKeys = [edge.NumSides]string{edge.Left: "edge.left", edge.Right: "edge.right", edge.Top: "edge.top", edge.Bottom: "edge.bottom"}

// Rewrite returns orig with only my_channel and the edge.* lines changed to want.
// Every other byte is kept: comments, timings, line endings and the byte order
// mark. Keys that are missing are appended (an edge that is not there and is 0
// stays out). The result is parsed again and must say exactly what was asked,
// with every other setting unchanged; otherwise it is an error and nothing
// should be written.
func Rewrite(orig []byte, want Channels) ([]byte, error) {
	if err := want.Validate(); err != nil {
		return nil, err
	}
	before, err := Parse(bytes.NewReader(orig))
	if err != nil {
		return nil, err
	}
	bom := ""
	body := orig
	if bytes.HasPrefix(body, []byte("\xef\xbb\xbf")) {
		bom, body = "\xef\xbb\xbf", body[3:]
	}
	nl := "\n"
	if bytes.Contains(body, []byte("\r\n")) {
		nl = "\r\n"
	}

	values := map[string]string{"my_channel": fmt.Sprint(want.My)}
	for side := edge.Left; side < edge.NumSides; side++ {
		if want.Edges[side] == 0 {
			values[channelKeys[side]] = "none"
		} else {
			values[channelKeys[side]] = fmt.Sprint(want.Edges[side])
		}
	}

	done := map[string]bool{}
	var out strings.Builder
	out.WriteString(bom)
	if len(body) == 0 {
		out.WriteString(header)
	}
	lines := strings.Split(string(body), "\n")
	for i, line := range lines {
		last := i == len(lines)-1
		raw := strings.TrimSuffix(line, "\r")
		hasCR := len(raw) != len(line)
		code, comment, hasComment := strings.Cut(raw, "#")
		key, _, _ := strings.Cut(strings.TrimSpace(code), "=")
		key = strings.TrimSpace(key)
		if v, ok := values[key]; ok && !done[key] {
			done[key] = true
			raw = key + " = " + v
			if hasComment {
				raw += "  #" + comment
			}
		}
		out.WriteString(raw)
		if hasCR {
			out.WriteString("\r")
		}
		if !last {
			out.WriteString("\n")
		}
	}
	// The text did not end with a newline (or was empty): end the last line.
	text := out.String()
	if len(body) > 0 && !strings.HasSuffix(text, "\n") {
		text += nl
	}
	add := func(key string) {
		if !done[key] {
			text += key + " = " + values[key] + nl
		}
	}
	add("my_channel")
	for side := edge.Left; side < edge.NumSides; side++ {
		if want.Edges[side] != 0 {
			add(channelKeys[side])
		}
	}

	if len(text) > maxFileSize {
		return nil, errors.New("el fichero de configuración sería demasiado grande")
	}
	after, err := Parse(strings.NewReader(text))
	if err != nil || after != before.Apply(want) {
		return nil, errors.New("la reescritura no coincide con lo pedido; no se guarda")
	}
	return []byte(text), nil
}
