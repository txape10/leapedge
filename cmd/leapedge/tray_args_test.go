package main

import "testing"

func TestParseTrayArgs(t *testing.T) {
	if p, err := parseTrayArgs(nil); err != nil || p != "" {
		t.Fatalf("sin argumentos: %q %v", p, err)
	}
	if p, err := parseTrayArgs([]string{"-config", `C:\x\config.txt`}); err != nil || p != `C:\x\config.txt` {
		t.Fatalf("-config: %q %v", p, err)
	}
	for _, bad := range [][]string{{"-servicio"}, {"suelto"}, {"-config"}, {"-config", "a", "b"}} {
		if _, err := parseTrayArgs(bad); err == nil {
			t.Errorf("%q aceptado", bad)
		}
	}
}
