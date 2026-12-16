// Package archtest holds the fitness functions of BLUEPRINT §12.10. Each check
// is a pure function over a package graph, a go.mod text or Go files that
// returns one message per violation; repo_test.go runs them on the real tree.
package archtest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
)

const modulePath = "github.com/evida360/tack"

// Package is a package of the module, with the go list fields the checks use.
type Package struct {
	ImportPath, Dir                                              string   // Dir is absolute
	Imports                                                      []string // of the non-test files
	GoFiles, CgoFiles, IgnoredGoFiles, TestGoFiles, XTestGoFiles []string
}

// Graph is the packages of the module.
type Graph []Package

// LoadGraph returns the module's packages from "go list -deps -json ./..." run in dir, the module root.
func LoadGraph(ctx context.Context, dir string) (Graph, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "go", "list", "-deps", "-json", "./...")
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("go list: %w\n%s", err, stderr.String())
	}
	var g Graph
	for dec := json.NewDecoder(&stdout); ; {
		var p Package
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			return g, nil
		} else if err != nil {
			return nil, fmt.Errorf("go list output: %w", err)
		}
		if _, ok := rel(p.ImportPath); ok {
			g = append(g, p)
		}
	}
}

// rel returns importPath relative to the module root ("." for package tack) and whether it is in the module.
func rel(importPath string) (string, bool) {
	if importPath == modulePath {
		return ".", true
	}
	return strings.CutPrefix(importPath, modulePath+"/")
}

// isStd applies the go command's rule: a standard import path has no dot in its first element.
func isStd(importPath string) bool {
	first, _, _ := strings.Cut(importPath, "/")
	return !strings.Contains(first, ".")
}

// matches reports whether path p equals a pattern or lies in one ending in "/...".
func matches(p string, patterns ...string) bool {
	return slices.ContainsFunc(patterns, func(pattern string) bool {
		dir, tree := strings.CutSuffix(pattern, "/...")
		return p == dir || (tree && strings.HasPrefix(p, dir+"/"))
	})
}

// eachImport collects what rule returns for each import of each package in g.
func eachImport(g Graph, rule func(from, imp string) string) []string {
	var out []string
	for _, p := range g {
		from, _ := rel(p.ImportPath)
		for _, imp := range p.Imports {
			if msg := rule(from, imp); msg != "" {
				out = append(out, msg)
			}
		}
	}
	return out
}

// CheckLayering reports packages missing from the layer table and imports that R1 forbids (FF-01).
func CheckLayering(g Graph) []string {
	table, pairs := layers(), sameLayer()
	var out []string
	for _, p := range g {
		from, _ := rel(p.ImportPath)
		lf, ok := layerOf(table, from)
		if !ok {
			out = append(out, fmt.Sprintf("R1: %s is not in the layer table", from))
			continue
		}
		for _, imp := range p.Imports {
			to, own := rel(imp)
			lt, known := layerOf(table, to)
			if own && known && (lt > lf || (lt == lf && !pairs[from+" "+to])) {
				out = append(out, fmt.Sprintf("R1: %s (L%d) imports %s (L%d)", from, lf, to, lt))
			}
		}
	}
	return out
}

// CheckLeaves reports non-standard imports of llm, observe, internal/clock and internal/ids (R2, FF-02).
func CheckLeaves(g Graph) []string {
	return eachImport(g, func(from, imp string) string {
		if isStd(imp) || !matches(from, "llm", "observe", "internal/clock", "internal/ids") {
			return ""
		}
		return fmt.Sprintf("R2: %s imports %s", from, imp)
	})
}

// CheckSDKConfinement reports third-party imports by packages that do not own the module (R3, FF-03).
// A module R3 does not list has no owner, which bans the modules of BLUEPRINT §13.2. The owner
// "_test.go files" matches no package: test imports are not checked. go-cmp's test kits: A-08.
func CheckSDKConfinement(g Graph) []string {
	owners := map[string][]string{
		"github.com/anthropics/anthropic-sdk-go/v2":       {"provider/anthropicmsg"},
		"github.com/google/jsonschema-go":                 {"schema"},
		"go.yaml.in/yaml/v4":                              {"internal/frontmatter"},
		"github.com/modelcontextprotocol/go-sdk":          {"mcpclient"},
		"github.com/JohannesKaufmann/html-to-markdown/v2": {"tools/web"},
		"github.com/bmatcuk/doublestar/v4":                {"tools/coding"},
		"mvdan.cc/sh/v3":                                  {"permission/bashrule", "tools/coding"},
		"golang.org/x/net":                                {"internal/cli", "tools/web"}, // http/httpproxy for doctor (A-51), html/charset for web_fetch (A-52)
		"github.com/google/go-cmp":                        {"session/storetest", "llm/providertest", "tacktest", "_test.go files"},
		"go.uber.org/goleak":                              {"_test.go files"},
	}
	return eachImport(g, func(from, imp string) string {
		if _, own := rel(imp); own || isStd(imp) {
			return ""
		}
		where := "no owner in R3"
		for mod, pkgs := range owners {
			if imp == mod || strings.HasPrefix(imp, mod+"/") {
				if slices.Contains(pkgs, from) {
					return ""
				}
				where = "allowed only in " + strings.Join(pkgs, ", ")
			}
		}
		return fmt.Sprintf("R3: %s imports %s (%s)", from, imp, where)
	})
}

// CheckNoProviderInCore reports provider/... imports by internal/loop, tack, core, compact, skill or prompt (R4, FF-04).
func CheckNoProviderInCore(g Graph) []string {
	return eachImport(g, func(from, imp string) string {
		to, own := rel(imp)
		if !own || !matches(to, "provider/...") || !matches(from, "internal/loop", ".", "core", "compact", "skill", "prompt") {
			return ""
		}
		return fmt.Sprintf("R4: %s imports %s", from, to)
	})
}
