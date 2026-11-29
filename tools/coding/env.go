package coding

import "strings"

// SafeEnv removes every variable whose upper-cased name ends with _KEY, _TOKEN, _SECRET,
// _PASSWORD or _CREDENTIALS. It then sets TACK_AGENT=1, GIT_TERMINAL_PROMPT=0, PAGER=cat and
// GIT_PAGER=cat: an existing value is replaced in place, a missing one is appended. The order of
// the other variables is kept.
func SafeEnv(env []string) []string {
	forced := [...][2]string{{"TACK_AGENT", "1"}, {"GIT_TERMINAL_PROMPT", "0"}, {"PAGER", "cat"}, {"GIT_PAGER", "cat"}}
	out := make([]string, 0, len(env)+len(forced))
	seen := map[string]bool{}
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if isSecretName(name) {
			continue
		}
		replaced := false
		for _, f := range forced {
			if name == f[0] {
				if !seen[name] {
					out = append(out, name+"="+f[1])
					seen[name] = true
				}
				replaced = true
				break
			}
		}
		if !replaced {
			out = append(out, kv)
		}
	}
	for _, f := range forced {
		if !seen[f[0]] {
			out = append(out, f[0]+"="+f[1])
		}
	}
	return out
}

func isSecretName(name string) bool {
	up := strings.ToUpper(name)
	for _, s := range [...]string{"_KEY", "_TOKEN", "_SECRET", "_PASSWORD", "_CREDENTIALS"} { // EC-SEC-05
		if strings.HasSuffix(up, s) {
			return true
		}
	}
	return false
}
