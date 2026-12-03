package source

// isDefaultDesktop reports whether name is the desktop of the user's session on
// Windows. The lock screen and UAC prompts use other desktops (Winlogon), and
// any doubt counts as not default, so the pointer is then taken as lost.
func isDefaultDesktop(name string) bool {
	return name == "Default"
}
