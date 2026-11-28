package archtest

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// CheckGoDirective reports a go directive other than go 1.26.0 in the go.mod text (DR-01, FF-10).
func CheckGoDirective(gomod string) []string {
	got := "missing"
	for line := range strings.Lines(gomod) {
		if f := strings.Fields(line); len(f) >= 2 && f[0] == "go" {
			got = f[1]
		}
	}
	if got == "1.26.0" {
		return nil
	}
	return []string{fmt.Sprintf("DR-01: go directive is %s, want 1.26.0", got)}
}

// CheckDependencyBudget reports more than 10 requires without "// indirect" in the go.mod text (AD-4, FF-11).
func CheckDependencyBudget(gomod string) []string {
	direct, inRequire := 0, false
	for line := range strings.Lines(gomod) {
		f := strings.Fields(line)
		switch {
		case len(f) > 0 && f[0] == "require":
			inRequire, f = len(f) == 2 && f[1] == "(", f[1:]
		case len(f) > 0 && f[0] == ")":
			inRequire = false
		case !inRequire:
			continue
		}
		if len(f) >= 2 && !strings.HasPrefix(f[0], "//") && !strings.Contains(line, "// indirect") {
			direct++
		}
	}
	if direct <= 10 {
		return nil
	}
	return []string{fmt.Sprintf("AD-4: %d direct requires, budget 10", direct)}
}

// File is a Go source file: its slash-separated path from the module root, and its content.
type File struct {
	Path string
	Src  []byte
}

// walk calls visit for every node of the _test.go files (test) or of the others (!test); at formats
// a position as "<file>:<line>". A file that does not parse is a violation.
func walk(files []File, test bool, visit func(f File, af *ast.File, n ast.Node, at func(token.Pos) string) []string) []string {
	var out []string
	for _, f := range files {
		if strings.HasSuffix(f.Path, "_test.go") != test {
			continue
		}
		fset := token.NewFileSet()
		af, err := parser.ParseFile(fset, f.Path, f.Src, parser.SkipObjectResolution)
		if err != nil {
			out = append(out, err.Error())
			continue
		}
		at := func(p token.Pos) string { return fmt.Sprintf("%s:%d", f.Path, fset.Position(p).Line) }
		ast.Inspect(af, func(n ast.Node) bool {
			out = append(out, visit(f, af, n, at)...)
			return true
		})
	}
	return out
}

// callee returns the selector and arguments of a call n shaped x.Name(...).
func callee(n ast.Node) (*ast.SelectorExpr, []ast.Expr) {
	if call, ok := n.(*ast.CallExpr); ok {
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
			return sel, call.Args
		}
	}
	return nil, nil
}

// isPkg reports whether x is af's name for the import importPath: its alias, or its last element.
func isPkg(af *ast.File, x ast.Expr, importPath string) bool {
	id, ok := x.(*ast.Ident)
	for _, s := range af.Imports {
		if p, _ := strconv.Unquote(s.Path.Value); ok && p == importPath {
			return (s.Name == nil && id.Name == path.Base(p)) || (s.Name != nil && id.Name == s.Name.Name)
		}
	}
	return false
}

// strLit returns the value of n when n is a string literal.
func strLit(n ast.Node) (string, bool) {
	lit, ok := n.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

// CheckNoPayloadLogging reports slog keys missing from BLUEPRINT §12.9 in
// non-test files (DR-10, FF-14): the literal keys of With, of Debug, Info,
// Warn, Error, their Context forms and Log when the message is a literal, and
// of slog.String and the other attribute constructors.
func CheckNoPayloadLogging(files []File) []string {
	allowed := strings.Fields("run_id session_id turn provider model tool call_id code status attempt delay_ms duration_ms tokens_in tokens_out cache_read cost_usd reason segment count error")
	attrs := strings.Fields("String Int Int64 Uint64 Float64 Bool Time Duration Any Group")
	kvFrom := map[string]int{"With": 0, "Debug": 1, "Info": 1, "Warn": 1, "Error": 1, "DebugContext": 2, "InfoContext": 2, "WarnContext": 2, "ErrorContext": 2, "Log": 3}
	literal := func(e ast.Expr) bool { _, ok := strLit(e); return ok }
	return walk(files, false, func(_ File, af *ast.File, n ast.Node, at func(token.Pos) string) []string {
		sel, args := callee(n)
		if sel == nil {
			return nil
		}
		var keys []ast.Expr
		if i, ok := kvFrom[sel.Sel.Name]; ok && len(args) > i && (i == 0 || literal(args[i-1])) {
			for ; i < len(args); i++ {
				if literal(args[i]) {
					keys = append(keys, args[i])
					i++ // skip the value
				}
			}
		} else if len(args) > 0 && slices.Contains(attrs, sel.Sel.Name) && isPkg(af, sel.X, "log/slog") {
			keys = args[:1]
		}
		var out []string
		for _, k := range keys {
			if s, ok := strLit(k); ok && !slices.Contains(allowed, s) {
				out = append(out, fmt.Sprintf("DR-10: slog key %q not allowed at %s", s, at(k.Pos())))
			}
		}
		return out
	})
}

// literals reports the string literals of non-test files that bad selects; this package holds the patterns.
func literals(files []File, format string, bad func(file, s string) bool) []string {
	return walk(files, false, func(f File, _ *ast.File, n ast.Node, at func(token.Pos) string) []string {
		s, ok := strLit(n)
		if !ok || path.Dir(f.Path) == "internal/archtest" || !bad(f.Path, s) {
			return nil
		}
		return []string{fmt.Sprintf(format, s, at(n.Pos()))}
	})
}

// CheckNoImpersonation reports non-test string literals containing "claude-code" (also in
// "anthropic-beta: claude-code") or CLAUDE_CODE_OAUTH_TOKEN (DR-17, FF-15).
func CheckNoImpersonation(files []File) []string {
	return literals(files, "DR-17: client impersonation string %q at %s", func(_, s string) bool {
		return strings.Contains(s, "claude-code") || strings.Contains(s, "CLAUDE_CODE_OAUTH_TOKEN")
	})
}

// CheckNoModelIDs reports non-test string literals shaped like model IDs ("claude-opus-5-5",
// "google/gemini-3.8-flash") outside models/, examples/ and testdata directories (DR-13, FF-19).
func CheckNoModelIDs(files []File) []string {
	id := regexp.MustCompile(`^([a-z0-9][a-z0-9.-]*/)?(claude|gemini|gpt|qwen|llama|mistral|deepseek|grok)[-0-9][a-z0-9.:_-]*$`)
	return literals(files, "DR-13: model ID %q at %s", func(file, s string) bool {
		return id.MatchString(s) && !matches(file, "models/...", "examples/...") && !strings.Contains("/"+file, "/testdata/")
	})
}

// CheckLeakChecks reports package directories whose _test.go files never call goleak.VerifyTestMain (DR-12, FF-16).
func CheckLeakChecks(files []File) []string {
	tested, checked := map[string]bool{}, map[string]bool{}
	out := walk(files, true, func(f File, af *ast.File, n ast.Node, _ func(token.Pos) string) []string {
		tested[path.Dir(f.Path)] = true
		if sel, _ := callee(n); sel != nil && sel.Sel.Name == "VerifyTestMain" && isPkg(af, sel.X, "go.uber.org/goleak") {
			checked[path.Dir(f.Path)] = true
		}
		return nil
	})
	for dir := range tested {
		if !checked[dir] {
			out = append(out, fmt.Sprintf("DR-12: package %s has tests but no goleak.VerifyTestMain", dir))
		}
	}
	slices.Sort(out)
	return out
}
