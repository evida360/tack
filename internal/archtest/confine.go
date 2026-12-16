package archtest

import (
	"fmt"
	"go/ast"
	"go/token"
	"path"
	"slices"
	"strings"
)

// CheckEdges reports imports of cmd/..., internal/cli or examples/..., except
// cmd/tack's import of internal/cli, the CLI's main calling cli.Main (R5, FF-05).
func CheckEdges(g Graph) []string {
	return eachImport(g, func(from, imp string) string {
		to, own := rel(imp)
		if !own || !matches(to, "cmd/...", "internal/cli", "examples/...") || from+" "+to == "cmd/tack internal/cli" {
			return ""
		}
		return fmt.Sprintf("R5: %s imports %s", from, to)
	})
}

// CheckProcesses reports os/exec imports outside the packages R6 allows (R6, FF-06).
func CheckProcesses(g Graph) []string {
	return eachImport(g, func(from, imp string) string {
		if imp != "os/exec" || matches(from, "tools/coding", "sandbox", "hook/command", "mcpclient", "internal/cli", "internal/tools/...", "internal/archtest") {
			return ""
		}
		return fmt.Sprintf("R6: %s imports os/exec", from)
	})
}

// CheckNetwork reports HTTP client code in non-test files outside the packages R7 allows (R7, FF-07):
// net/http's DefaultClient or Get, Head, Post and PostForm, which use it, and http.Client literals without
// a Transport. Using net/http types is allowed, so a RoundTripper or a client on an injected transport passes.
func CheckNetwork(files []File) []string {
	clientUse := strings.Fields("DefaultClient Get Head Post PostForm")
	return walk(files, false, func(f File, af *ast.File, n ast.Node, at func(token.Pos) string) []string {
		if matches(path.Dir(f.Path), "provider/...", "mcpclient", "tools/web", "internal/cli") {
			return nil
		}
		hit := false
		switch n := n.(type) {
		case *ast.SelectorExpr:
			hit = slices.Contains(clientUse, n.Sel.Name) && isPkg(af, n.X, "net/http")
		case *ast.CompositeLit:
			sel, ok := n.Type.(*ast.SelectorExpr)
			hit = ok && sel.Sel.Name == "Client" && isPkg(af, sel.X, "net/http") && !slices.ContainsFunc(n.Elts, func(e ast.Expr) bool {
				kv, ok := e.(*ast.KeyValueExpr)
				if !ok {
					return false
				}
				key, ok := kv.Key.(*ast.Ident)
				return ok && key.Name == "Transport"
			})
		}
		if !hit {
			return nil
		}
		return []string{fmt.Sprintf("R7: HTTP client at %s", at(n.Pos()))}
	})
}

// CheckSessionWrites reports calls shaped like session.Store.Append, a method Append with four arguments, in
// non-test files outside internal/loop and the packages R8 exempts: the session package (Fork), the stores
// memstore and filestore, and storetest (R8, FF-08). Without types, the call's shape stands in for its receiver.
func CheckSessionWrites(files []File) []string {
	return walk(files, false, func(f File, _ *ast.File, n ast.Node, at func(token.Pos) string) []string {
		sel, args := callee(n)
		if sel == nil || sel.Sel.Name != "Append" || len(args) != 4 ||
			matches(path.Dir(f.Path), "internal/loop", "session", "session/memstore", "session/filestore", "session/storetest") {
			return nil
		}
		return []string{fmt.Sprintf("R8: session entries appended outside internal/loop at %s", at(n.Pos()))}
	})
}
