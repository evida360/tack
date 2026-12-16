package coding

import (
	"slices"
	"testing"
)

func TestSafeEnv(t *testing.T) {
	// E15-S01 AC-7; KEYBOARD now goes too, since KEY anywhere in a name drops it (M3-C2-2)
	in := []string{"OPENROUTER_API_KEY=k", "MY_TOKEN=t", "db_password=p", "PATH=/bin", "HOME=/h", "PAGER=less", "APP_SECRET=s", "X_CREDENTIALS=c", "KEYBOARD=1"}
	want := []string{"PATH=/bin", "HOME=/h", "PAGER=cat", "TACK_AGENT=1", "GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat"}
	if got := SafeEnv(in); !slices.Equal(got, want) {
		t.Errorf("SafeEnv = %q, want %q", got, want)
	}
	if got := SafeEnv([]string{"OPENROUTER_API_KEY=k", "MY_TOKEN=t", "db_password=p", "PATH=/bin", "HOME=/h", "PAGER=less"}); !slices.Equal(got, want) {
		t.Errorf("SafeEnv = %q, want %q", got, want)
	}
}

func TestSafeEnv_KeepsGitIdentity(t *testing.T) {
	// S4 follow-up of M3-C2-2: GIT_AUTHOR_* and GIT_COMMITTER_* contain AUTH but name no secret;
	// dropping them breaks commit authorship.
	in := []string{"GIT_AUTHOR_NAME=A", "GIT_AUTHOR_EMAIL=a@x", "GIT_AUTHOR_DATE=d", "GIT_COMMITTER_NAME=C", "GIT_COMMITTER_EMAIL=c@x", "GIT_AUTH_TOKEN=t"}
	want := []string{"GIT_AUTHOR_NAME=A", "GIT_AUTHOR_EMAIL=a@x", "GIT_AUTHOR_DATE=d", "GIT_COMMITTER_NAME=C", "GIT_COMMITTER_EMAIL=c@x",
		"TACK_AGENT=1", "GIT_TERMINAL_PROMPT=0", "PAGER=cat", "GIT_PAGER=cat"}
	if got := SafeEnv(in); !slices.Equal(got, want) {
		t.Errorf("SafeEnv =\n%q\nwant\n%q", got, want)
	}
}

func TestSafeEnv_NoSecretsLeft(t *testing.T) {
	// M3-C2-2: the verifier's probe list, plus the variable the CLI configuration names.
	in := []string{
		"OPENROUTER_API_KEY=k", "PGPASSWORD=p", "DATABASE_URL=postgres://u:p@db/app", "SSH_AUTH_SOCK=/tmp/agent",
		"AWS_ACCESS_KEY_ID=a", "AWS_REGION=eu", "TACK_QWEN=q", "APIKEY=k", "GPG_AGENT_INFO=x", "GITHUB_OAUTH=o",
		"REDIS_URL=redis://:secret@cache:6379", "SENTRY_DSN=https://pub:priv@sentry/1", "MY_CREDENTIAL=c", "X_PASSWD=p",
		"PATH=/bin", "HOME=/h", "PUBLIC_URL=https://example.com/app", "LANG=C.UTF-8",
	}
	want := []string{"PATH=/bin", "HOME=/h", "PUBLIC_URL=https://example.com/app", "LANG=C.UTF-8",
		"TACK_AGENT=1", "GIT_TERMINAL_PROMPT=0", "PAGER=cat", "GIT_PAGER=cat"}
	if got := SafeEnv(in, "TACK_QWEN"); !slices.Equal(got, want) {
		t.Errorf("SafeEnv =\n%q\nwant\n%q", got, want)
	}
}
