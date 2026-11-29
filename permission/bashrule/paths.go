package bashrule

import (
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// WritePaths returns the targets of the output redirections in cmd (>, >>, >|, &>, &>> and their
// numbered forms such as 2>; >& with a file name too), in source order. A target that is not a
// plain literal, or that starts with "~", is returned as "?". When cmd contains a cd or pushd
// command anywhere, every relative target is returned as "?". Input that does not parse is an
// error.
func WritePaths(cmd string) ([]string, error) {
	file, err := syntax.NewParser().Parse(strings.NewReader(cmd), "")
	if err != nil {
		return nil, err
	}
	out := []string{}
	changesDir := false
	syntax.Walk(file, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.CallExpr:
			if len(n.Args) > 0 {
				if name, ok := literalText(n.Args[0], false); ok && (name == "cd" || name == "pushd") {
					changesDir = true
				}
			}
		case *syntax.Redirect:
			if target, ok := redirectTarget(n); ok {
				out = append(out, target)
			}
		}
		return true
	})
	if changesDir {
		for i, p := range out {
			if !strings.HasPrefix(p, "/") {
				out[i] = "?"
			}
		}
	}
	return out, nil
}

// redirectTarget returns the file r writes to, if it is an output redirection to a file.
func redirectTarget(r *syntax.Redirect) (string, bool) {
	switch r.Op {
	case syntax.RdrOut, syntax.AppOut, syntax.RdrClob, syntax.RdrAll, syntax.AppAll, syntax.RdrAllClob, syntax.AppAllClob:
	case syntax.DplOut:
		// 2>&1 and >&2 duplicate a descriptor; >&file writes to a file.
		if text, ok := literalText(r.Word, false); ok && (text == "-" || isDigits(text)) {
			return "", false
		}
	default:
		return "", false
	}
	text, ok := literalText(r.Word, false)
	if !ok || text == "" || strings.HasPrefix(text, "~") {
		return "?", true
	}
	return text, true
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
