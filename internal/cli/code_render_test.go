package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestToolSummary(t *testing.T) {
	// E16-S03 AC-1 (the summary of a CP-SCR07-20 line)
	long := strings.Repeat("é", 100)
	for _, tc := range []struct {
		name, input, want string
	}{
		{"Read", `{"file_path":"a/b.go"}`, "a/b.go"},
		{"Write", `{"file_path":"new.txt","content":"x"}`, "new.txt"},
		{"Edit", `{"file_path":"c.go","old_string":"a","new_string":"b"}`, "c.go"},
		{"Glob", `{"pattern":"**/*.go"}`, "**/*.go"},
		{"Grep", `{"pattern":"func main","path":"cmd"}`, "func main"},
		{"Bash", `{"command":"go test ./...","description":"Run the tests"}`, "Run the tests"},
		{"Bash", `{"command":"go test ./..."}`, "go test ./..."},
		{"Bash", `{"command":"echo a\n  echo b"}`, "echo a echo b"},
		{"web_fetch", `{"url":"https://example.com/x"}`, "https://example.com/x"},
		{"tasks", `{"tasks":[]}`, ""},
		{"Read", `not json`, ""},
		{"Read", `{"file_path":"` + long + `"}`, strings.Repeat("é", 79) + "…"},
		{"Read", `{"file_path":"` + strings.Repeat("é", 80) + `"}`, strings.Repeat("é", 80)},
	} {
		if got := toolSummary(tc.name, json.RawMessage(tc.input)); got != tc.want {
			t.Errorf("toolSummary(%s, %s) = %q, want %q", tc.name, tc.input, got, tc.want)
		}
	}
}
