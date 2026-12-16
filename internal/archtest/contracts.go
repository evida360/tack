package archtest

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"path"
	"slices"
	"strings"
)

// contractFiles returns the frozen contract files of R9 (BLUEPRINT §12.2.2) besides the non-test files of llm.
func contractFiles() []string {
	return []string{
		"tack.go", "core/core.go", "hook/hook.go", "observe/observe.go",
		"permission/permission.go", "session/session.go", "tool/tool.go",
	}
}

func isContractFile(p string) bool {
	return slices.Contains(contractFiles(), p) || (path.Dir(p) == "llm" && !strings.HasSuffix(p, "_test.go"))
}

// ExtractContracts returns the exported declarations of the contract files among files, sorted by
// path, as formatted Go source without comments, function bodies, var initialisers, unexported
// declarations, unexported struct fields and interface methods, and methods of unexported types
// (FF-09). A contract file missing from files is missing from the extract, so it shows up as a diff.
func ExtractContracts(files []File) (string, error) {
	var picked []File
	for _, f := range files {
		if isContractFile(f.Path) {
			picked = append(picked, f)
		}
	}
	slices.SortFunc(picked, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	var out bytes.Buffer
	cfg := printer.Config{Mode: printer.UseSpaces | printer.TabIndent, Tabwidth: 8}
	for _, f := range picked {
		fset := token.NewFileSet()
		af, err := parser.ParseFile(fset, f.Path, f.Src, parser.SkipObjectResolution) // no ParseComments: comments are dropped
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&out, "// ==== %s ====\n\n", f.Path)
		for _, d := range af.Decls {
			if d = exportedDecl(d); d == nil {
				continue
			}
			if err := cfg.Fprint(&out, fset, d); err != nil {
				return "", err
			}
			out.WriteString("\n\n")
		}
	}
	return out.String(), nil
}

// exportedDecl returns d reduced to its exported part, or nil when nothing is left.
func exportedDecl(d ast.Decl) ast.Decl {
	switch d := d.(type) {
	case *ast.FuncDecl:
		if !d.Name.IsExported() || (d.Recv != nil && !exportedRecv(d.Recv)) {
			return nil
		}
		d.Body, d.Doc = nil, nil
		return d
	case *ast.GenDecl:
		if d.Tok == token.IMPORT {
			return nil
		}
		var specs []ast.Spec
		for _, s := range d.Specs {
			switch s := s.(type) {
			case *ast.TypeSpec:
				if s.Name.IsExported() {
					s.Doc, s.Comment = nil, nil
					s.Type = exportedType(s.Type)
					specs = append(specs, s)
				}
			case *ast.ValueSpec:
				var names []*ast.Ident
				for _, n := range s.Names {
					if n.IsExported() {
						names = append(names, n)
					}
				}
				if len(names) == 0 {
					continue
				}
				if len(names) != len(s.Names) {
					s.Values = nil // a mixed spec cannot keep positional values
				}
				s.Names, s.Doc, s.Comment = names, nil, nil
				if d.Tok == token.VAR {
					s.Values = nil
				}
				specs = append(specs, s)
			}
		}
		if len(specs) == 0 {
			return nil
		}
		d.Specs, d.Doc = specs, nil
		return d
	}
	return nil
}

// exportedRecv reports whether the receiver type of a method is an exported type name.
func exportedRecv(r *ast.FieldList) bool {
	if len(r.List) != 1 {
		return false
	}
	t := r.List[0].Type
	for {
		switch x := t.(type) {
		case *ast.StarExpr:
			t = x.X
		case *ast.IndexExpr:
			t = x.X
		case *ast.IndexListExpr:
			t = x.X
		case *ast.Ident:
			return x.IsExported()
		default:
			return false
		}
	}
}

// exportedType drops unexported fields and methods from struct and interface types, and comments from all fields.
func exportedType(t ast.Expr) ast.Expr {
	var fields *ast.FieldList
	switch t := t.(type) {
	case *ast.StructType:
		fields = t.Fields
	case *ast.InterfaceType:
		fields = t.Methods
	default:
		return t
	}
	var kept []*ast.Field
	for _, f := range fields.List {
		f.Doc, f.Comment = nil, nil
		if len(f.Names) == 0 { // embedded type or interface element
			kept = append(kept, f)
			continue
		}
		var names []*ast.Ident
		for _, n := range f.Names {
			if n.IsExported() {
				names = append(names, n)
			}
		}
		if len(names) > 0 {
			f.Names = names
			kept = append(kept, f)
		}
	}
	fields.List = kept
	return t
}

// CheckContracts reports a difference between the extract of files and the golden text as one
// message holding a unified diff (FF-09, R9; changes go through a CCR, BLUEPRINT §18.5).
func CheckContracts(files []File, golden string) []string {
	got, err := ExtractContracts(files)
	if err != nil {
		return []string{"R9: " + err.Error()}
	}
	if got == golden {
		return nil
	}
	return []string{"R9: frozen contract changed; only a Contract Change Request may do this (§18.5):\n" + unifiedDiff(golden, got)}
}

// edit is one line of a diff: ' ' (kept), '-' (only in want) or '+' (only in got).
type edit struct {
	op   byte
	text string
}

// unifiedDiff returns a line diff of want against got in unified format, with two lines of context.
func unifiedDiff(want, got string) string {
	a, b := strings.Split(want, "\n"), strings.Split(got, "\n")
	// lcs[i][j] is the longest common subsequence of a[i:] and b[j:].
	lcs := make([][]int, len(a)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var edits []edit
	for i, j := 0, 0; i < len(a) || j < len(b); {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			edits = append(edits, edit{' ', a[i]})
			i, j = i+1, j+1
		case j < len(b) && (i == len(a) || lcs[i][j+1] >= lcs[i+1][j]):
			edits = append(edits, edit{'+', b[j]})
			j++
		default:
			edits = append(edits, edit{'-', a[i]})
			i++
		}
	}
	const context = 2
	var out strings.Builder
	out.WriteString("--- contracts.golden\n+++ extracted\n")
	for k := 0; k < len(edits); {
		if edits[k].op == ' ' {
			k++
			continue
		}
		start := max(k-context, 0)
		end := k
		for end < len(edits) && slices.IndexFunc(edits[end:min(end+2*context+1, len(edits))], func(e edit) bool { return e.op != ' ' }) >= 0 {
			end++
		}
		end = min(end+context, len(edits))
		fmt.Fprintf(&out, "@@ hunk at golden line %d @@\n", countOps(edits[:start], ' ', '-')+1)
		for _, e := range edits[start:end] {
			out.WriteString(string(e.op) + e.text + "\n")
		}
		k = end
	}
	return out.String()
}

func countOps(edits []edit, ops ...byte) int {
	n := 0
	for _, e := range edits {
		if slices.Contains(ops, e.op) {
			n++
		}
	}
	return n
}
