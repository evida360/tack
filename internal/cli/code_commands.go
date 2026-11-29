package cli

// slash handles one line that starts with "/" and reports whether the session ends. This version
// knows only /exit and lists the commands (CP-SCR07-11) for anything else; E16-S04 replaces it.
func (s *codeSession) slash(line string) bool {
	if line == exitCommand {
		return true
	}
	say(s.stdout, "CP-SCR07-11", nil)
	return false
}
