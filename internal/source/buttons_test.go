package source

import "testing"

func TestMouseButtonKeysAreOnlyMouseButtons(t *testing.T) {
	mouse := map[int]bool{0x01: true, 0x02: true, 0x04: true, 0x05: true, 0x06: true}
	seen := map[int]bool{}
	for _, k := range MouseButtonKeys {
		if !mouse[k] {
			t.Errorf("0x%02X is not a mouse button: LeapEdge must never read the keyboard", k)
		}
		if seen[k] {
			t.Errorf("0x%02X repeated", k)
		}
		seen[k] = true
	}
}
