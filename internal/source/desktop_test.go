package source

import "testing"

func TestIsDefaultDesktop(t *testing.T) {
	for name, want := range map[string]bool{
		"Default":      true,
		"Winlogon":     false,
		"Disconnect":   false,
		"Screen-saver": false,
		"":             false,
		"default":      false,
		"Default ":     false,
	} {
		if got := isDefaultDesktop(name); got != want {
			t.Errorf("isDefaultDesktop(%q) = %v, quiero %v", name, got, want)
		}
	}
}
