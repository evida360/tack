package coding

import (
	"slices"
	"testing"
)

func TestSafeEnv(t *testing.T) {
	// E15-S01 AC-7
	in := []string{"OPENROUTER_API_KEY=k", "MY_TOKEN=t", "db_password=p", "PATH=/bin", "HOME=/h", "PAGER=less", "APP_SECRET=s", "X_CREDENTIALS=c", "KEYBOARD=1"}
	want := []string{"PATH=/bin", "HOME=/h", "PAGER=cat", "KEYBOARD=1", "TACK_AGENT=1", "GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat"}
	if got := SafeEnv(in); !slices.Equal(got, want) {
		t.Errorf("SafeEnv = %q, want %q", got, want)
	}
	want = []string{"PATH=/bin", "HOME=/h", "PAGER=cat", "TACK_AGENT=1", "GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat"}
	if got := SafeEnv([]string{"OPENROUTER_API_KEY=k", "MY_TOKEN=t", "db_password=p", "PATH=/bin", "HOME=/h", "PAGER=less"}); !slices.Equal(got, want) {
		t.Errorf("SafeEnv = %q, want %q", got, want)
	}
}
