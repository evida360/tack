package coding

import (
	"fmt"
	"testing"
)

func TestCopy_Placeholders(t *testing.T) {
	// E14-S01 AC-9
	cases := []struct {
		name   string
		format string
		args   []any
		want   string
	}{
		{"CP-SCR10-6", msgTruncated, []any{12}, "[output truncated: 12 more characters]"},
		{"CP-SCR10-19", msgOutsideWorkspace, []any{"../x", "/r"}, "Error: ../x is outside the workspace /r."},
		{"CP-SCR10-21", msgEditBeforeRead, []any{"a.go"}, "Error: read a.go before editing it."},
		{"CP-SCR10-22", msgStaleFile, []any{"a.go"}, "Error: a.go changed since it was last read. Read it again before editing."},
		{"CP-SCR10-38", descRead, nil, "Read a file from the workspace. Returns numbered lines (cat -n format), at most 2000 lines starting at offset; use offset and limit to page through long files. Images are returned as images when the model supports them. Read a file before you edit it."},
		{"CP-SCR10-39", descWrite, nil, "Write a file in the workspace, creating parent directories as needed. An existing file is replaced, and you must read it first. Prefer Edit for changes to existing files."},
		{"CP-SCR10-40", descEdit, nil, "Replace exact text in a file. old_string must match the file exactly, including whitespace and indentation, and must occur once unless replace_all is true. You must read the file before editing it."},
		{"CP-SCR10-41", descGlob, nil, "Find files whose path matches a glob pattern such as **/*.go or src/**/*.ts. Returns workspace-relative paths, most recently modified first. Files ignored by .gitignore are skipped."},
		{"CP-SCR10-42", descGrep, nil, "Search file contents with a regular expression (RE2 syntax). Narrow the search with path and glob. output_mode is files_with_matches (default), content (matching lines, with optional context lines) or count. Ignored and binary files are skipped."},
		{"CP-SCR10-43", descBash, []any{120, 600}, "Run a shell command in the workspace and return its combined output. The working directory persists between calls; other shell state, such as variables, does not. Commands stop after 120 seconds unless timeout (in milliseconds, at most 600 seconds) says otherwise. Prefer Read, Edit, Glob and Grep over cat, sed, find and grep."},
		{"CP-SCR10-44", descBashBackground, nil, " Set run_in_background to true for commands that keep running, such as servers or watchers, and read their output later with BashOutput."},
		{"CP-SCR10-45", descBashOutput, nil, "Read the new output and the status of a background shell started with run_in_background. Each call returns only the output produced since the previous call."},
		{"CP-SCR10-46", descKillShell, nil, "Stop a background shell by its shell_id."},
		{"CP-SCR10-63", msgNotFound, []any{"a.go"}, "Error: a.go does not exist."},
		{"CP-SCR10-64", msgIsDir, []any{"d"}, "Error: d is a directory, not a file."},
		{"CP-SCR10-65", msgNotDir, []any{"f"}, "Error: f is not a directory."},
		{"CP-SCR10-66", msgBinary, []any{"bin.dat", 1024}, "Error: bin.dat is a binary file (1024 bytes) and cannot be shown as text."},
		{"CP-SCR10-67", msgEmptyFile, []any{"e.txt"}, "The file e.txt is empty."},
		{"CP-SCR10-68", msgOffsetPastEnd, []any{"a.txt", 3, 10}, "The file a.txt has 3 lines; offset 10 is past the end."},
		{"CP-SCR10-69", msgLineTruncated, []any{7}, " … [line truncated: 7 more characters]"},
		{"CP-SCR10-70", msgMoreLines, []any{5, 2001}, "[5 more lines; continue with offset 2001]"},
		{"CP-SCR10-71", msgImageUnsupported, []any{"i.png"}, "Error: i.png is an image, and images cannot be shown to this model."},
		{"CP-SCR10-72", msgReadFailed, []any{"a.go", "permission denied"}, "Error: cannot read a.go: permission denied."},
		{"CP-SCR10-73", msgWriteOK, []any{42, "a.go"}, "Wrote 42 bytes to a.go."},
		{"CP-SCR10-74", msgWriteFailed, []any{"a.go", "disk full"}, "Error: cannot write a.go: disk full."},
		{"CP-SCR10-75", msgEditOK, []any{"a.go"}, "Edited a.go. The changed lines now read:"},
		{"CP-SCR10-76", msgEditAllOK, []any{"a.go", 4}, "Edited a.go: replaced 4 occurrences."},
		{"CP-SCR10-77", msgOldMissing, []any{"a.go"}, "Error: old_string was not found in a.go. Read the file again and copy the text exactly, including whitespace."},
		{"CP-SCR10-78", msgOldRepeated, []any{3, "a.txt"}, "Error: old_string appears 3 times in a.txt. Include more surrounding text to make it unique, or set replace_all to true."},
		{"CP-SCR10-79", msgIdentical, nil, "Error: old_string and new_string are identical."},
		{"CP-SCR10-80", msgNoFiles, nil, "No files found."},
		{"CP-SCR10-81", msgNoMatches, nil, "No matches found."},
		{"CP-SCR10-82", msgResultsTruncated, []any{2, 5}, "[results truncated: showing 2 of 5; narrow the pattern or path]"},
		{"CP-SCR10-83", msgBadGlob, []any{"syntax error in pattern"}, "Error: invalid glob pattern: syntax error in pattern"},
		{"CP-SCR10-84", msgBadRegexp, []any{"missing closing )"}, "Error: invalid regular expression: missing closing )"},
		{"CP-SCR10-85", msgExitCode, []any{2}, "[exit code 2]"},
		{"CP-SCR10-86", msgNoOutput, nil, "(no output)"},
		{"CP-SCR10-87", msgCommandTimeout, []any{5, "partial"}, "Error: the command did not finish within 5 seconds and was stopped. Output so far:\npartial"},
		{"CP-SCR10-88", msgDirReset, []any{"/r", "it is outside the workspace"}, "[working directory reset to /r: it is outside the workspace]"},
		{"CP-SCR10-89", msgBgStarted, []any{"sh1", "sh1"}, "Started background shell sh1. Read its output with BashOutput using shell_id sh1."},
		{"CP-SCR10-90", msgShellRunning, []any{"sh1"}, "[shell sh1 is still running]"},
		{"CP-SCR10-91", msgShellFinished, []any{"sh1", 0}, "[shell sh1 finished with exit code 0]"},
		{"CP-SCR10-92", msgShellStopped, []any{"sh1"}, "[shell sh1 was stopped]"},
		{"CP-SCR10-93", msgNoNewOutput, nil, "(no new output)"},
		{"CP-SCR10-94", msgUnknownShell, []any{"sh9"}, "Error: there is no background shell with id sh9."},
		{"CP-SCR10-95", msgShellStoppedOK, []any{"sh1"}, "Stopped background shell sh1."},
		{"CP-SCR10-96", msgTooManyShells, []any{8}, "Error: at most 8 background shells can run at once. Stop one with KillShell first."},
		{"CP-SCR10-97", msgSandboxHint, []any{"seatbelt"}, "[note: this command ran in a sandbox (seatbelt). The failure above may come from that restriction.]"},
	}
	for _, c := range cases {
		if got := fmt.Sprintf(c.format, c.args...); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestResult_Helpers(t *testing.T) {
	// E14-S01 AC-9
	if r := errorResult(msgNotFound, "a.go"); !r.IsError || r.Text != "Error: a.go does not exist." {
		t.Errorf("errorResult = %+v", r)
	}
	if r := textResult(msgNoFiles); r.IsError || r.Text != "No files found." {
		t.Errorf("textResult = %+v", r)
	}
}
