package loop

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// copyDirs are the packages whose non-test code carries model-facing copy.
var copyDirs = []string{".", "../../compact", "../../skill", "../cli"}

var (
	rowRe         = regexp.MustCompile(`(?m)^\| (CP-SCR(?:08|10)-\d+) \|(.*)$`)
	idRe          = regexp.MustCompile(`CP-SCR10-(\d+)`)
	quotedHoldRe  = regexp.MustCompile(`"\{[^}]*\}"`)
	placeholderRe = regexp.MustCompile(`\{[^}]*\}|%[sdq]`)
)

// normalise turns every placeholder into one marker so a blueprint row and a Go template compare.
// %q is a quoted placeholder, like "{name}" in the blueprint.
func normalise(s string) string {
	s = quotedHoldRe.ReplaceAllString(s, `"§"`)
	s = strings.ReplaceAll(s, "%q", `"§"`)
	return placeholderRe.ReplaceAllString(s, "§")
}

// blueprintRows returns the English text of every CP-SCR08 and CP-SCR10 row, and the two
// multi-line blocks (CP-SCR10-14 and CP-SCR10-15), all normalised.
func blueprintRows(t *testing.T) map[string]string {
	t.Helper()
	data, err := os.ReadFile("../../docs/BLUEPRINT.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(data)
	rows := map[string]string{}
	for _, m := range rowRe.FindAllStringSubmatch(doc, -1) {
		cols := strings.Split(m[2], " | ")
		if len(cols) < 3 {
			continue
		}
		if strings.HasPrefix(m[1], "CP-SCR08") {
			rows[m[1]] = normalise(strings.TrimSpace(cols[2]))
			continue
		}
		text := strings.TrimSpace(cols[2])
		if !strings.HasPrefix(text, "`") || !strings.HasSuffix(text, "`") {
			continue // "see block ..." rows are read from their blocks
		}
		text = strings.ReplaceAll(text[1:len(text)-1], `\n`, "\n")
		rows[m[1]] = normalise(text)
	}
	for _, id := range []string{"14", "15"} {
		start := strings.Index(doc, "**CP-SCR10-"+id+" ")
		if start < 0 {
			t.Fatalf("block CP-SCR10-%s not found", id)
		}
		rest := doc[start:]
		open := strings.Index(rest, "```\n")
		end := strings.Index(rest[open+4:], "\n```")
		rows["CP-SCR10-"+id] = normalise(rest[open+4 : open+4+end])
	}
	return rows
}

// literal evaluates a string expression; every operand that is not a literal becomes a marker.
func literal(e ast.Expr) (string, bool) {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(x.Value)
		return s, err == nil
	case *ast.BinaryExpr:
		if x.Op != token.ADD {
			return "", false
		}
		l, lok := literal(x.X)
		r, rok := literal(x.Y)
		if !lok && !rok {
			return "", false
		}
		if !lok {
			l = "§"
		}
		if !rok {
			r = "§"
		}
		return l + r, true
	case *ast.ParenExpr:
		return literal(x.X)
	}
	return "", false
}

// scanDir returns the normalised string literals of the non-test code of dir, and the CP-SCR10 IDs
// its comments name.
func scanDir(t *testing.T, dir string) (lits, ids map[string]bool) {
	t.Helper()
	lits, ids = map[string]bool{}, map[string]bool{}
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		for _, cg := range f.Comments {
			for _, m := range idRe.FindAllStringSubmatch(cg.Text(), -1) {
				ids["CP-SCR10-"+m[1]] = true
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if e, ok := n.(ast.Expr); ok {
				if s, ok := literal(e); ok {
					lits[normalise(s)] = true
				}
			}
			return true
		})
	}
	return lits, ids
}

// matches reports whether the normalised row text appears as one literal, or as two literals
// around one placeholder (the wrapper rows CP-SCR10-16 and CP-SCR10-26).
func matches(text string, lits map[string]bool) bool {
	if lits[text] {
		return true
	}
	for a := range lits {
		if a != "" && strings.HasPrefix(text, a+"§") && lits[strings.TrimPrefix(text, a+"§")] {
			return true
		}
	}
	return false
}

// checkCopy returns the problems of one package: an ID without a row, or a row no literal equals.
func checkCopy(rows map[string]string, lits, ids map[string]bool) []string {
	var problems []string
	for id := range ids {
		row, ok := rows[id]
		if !ok {
			problems = append(problems, id+": no row in BLUEPRINT §11")
			continue
		}
		if !matches(row, lits) {
			problems = append(problems, id+": no string in the code equals "+strconv.Quote(row))
		}
	}
	return problems
}

func TestModelCopy(t *testing.T) {
	// GATE-1 FF-18
	rows := blueprintRows(t)
	if len(rows) < 100 {
		t.Fatalf("parsed only %d rows", len(rows))
	}
	for _, dir := range copyDirs {
		lits, ids := scanDir(t, dir)
		if dir == "." { // every constant of copy.go is checked, with or without a comment ID
			for i := 1; i <= 14; i++ {
				ids["CP-SCR08-"+strconv.Itoa(i)] = true
			}
			for _, i := range []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 16, 23, 26} {
				ids["CP-SCR10-"+strconv.Itoa(i)] = true
			}
		}
		if len(ids) == 0 {
			t.Errorf("%s names no CP-SCR10 ID", dir)
		}
		for _, p := range checkCopy(rows, lits, ids) {
			t.Errorf("%s: %s", dir, p)
		}
	}
}

func TestModelCopy_FailsOnChangedString(t *testing.T) {
	// GATE-1 FF-18
	rows := blueprintRows(t)
	lits, _ := scanDir(t, ".")
	ids := map[string]bool{"CP-SCR10-5": true}
	if p := checkCopy(rows, lits, ids); len(p) != 0 {
		t.Fatalf("unchanged string reports %v", p)
	}
	delete(lits, normalise(TextToolCrashed))
	lits[normalise(TextToolCrashed+" ")] = true
	problems := checkCopy(rows, lits, ids)
	if len(problems) != 1 || !strings.HasPrefix(problems[0], "CP-SCR10-5:") {
		t.Fatalf("problems = %v, want exactly one for CP-SCR10-5", problems)
	}
	if p := checkCopy(rows, lits, map[string]bool{"CP-SCR10-9999": true}); len(p) != 1 {
		t.Fatalf("unknown ID problems = %v", p)
	}
}
