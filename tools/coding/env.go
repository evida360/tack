package coding

import (
	"net/url"
	"slices"
	"strings"
)

// SafeEnv removes the variables that may hold secrets (isSecret) and every variable named in drop,
// such as the API key variable the CLI configuration names (M3-C2-2). It then sets TACK_AGENT=1,
// GIT_TERMINAL_PROMPT=0, PAGER=cat and GIT_PAGER=cat: an existing value is replaced in place, a
// missing one is appended. The order of the other variables is kept.
func SafeEnv(env []string, drop ...string) []string {
	forced := [...][2]string{{"TACK_AGENT", "1"}, {"GIT_TERMINAL_PROMPT", "0"}, {"PAGER", "cat"}, {"GIT_PAGER", "cat"}}
	out := make([]string, 0, len(env)+len(forced))
	seen := map[string]bool{}
	for _, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		if isSecret(name, value) || slices.Contains(drop, name) {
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

// isSecret reports whether a variable may hold a secret (EC-SEC-05, M3-C2-2): its upper-cased name
// contains KEY, TOKEN, SECRET, PASSW, CREDENTIAL or AUTH (except GIT_AUTHOR_* and GIT_COMMITTER_*);
// it is GPG_AGENT_INFO or an AWS_ variable;
// or its name ends in _URL or _DSN and its value is a URL with a password (user:pass@).
func isSecret(name, value string) bool {
	up := strings.ToUpper(name)
	// Git's identity variables contain AUTH but name no secret; commits need them.
	if strings.HasPrefix(up, "GIT_AUTHOR_") || strings.HasPrefix(up, "GIT_COMMITTER_") {
		return false
	}
	for _, s := range [...]string{"KEY", "TOKEN", "SECRET", "PASSW", "CREDENTIAL", "AUTH"} {
		if strings.Contains(up, s) {
			return true
		}
	}
	if up == "GPG_AGENT_INFO" || strings.HasPrefix(up, "AWS_") {
		return true
	}
	if strings.HasSuffix(up, "_URL") || strings.HasSuffix(up, "_DSN") {
		if u, err := url.Parse(value); err == nil && u.User != nil {
			if _, ok := u.User.Password(); ok {
				return true
			}
		}
	}
	return false
}
