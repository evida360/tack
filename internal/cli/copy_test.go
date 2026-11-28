package cli

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// blueprintRows returns the CP-SCR02…09 rows of BLUEPRINT §11 as id -> {fa, en}.
func blueprintRows(t *testing.T) map[string]entry {
	t.Helper()
	raw, err := os.ReadFile("../../docs/BLUEPRINT.md")
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]entry{}
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(line, "| CP-SCR0") {
			continue
		}
		cells := strings.Split(line, " | ")
		id := strings.TrimPrefix(strings.TrimSpace(cells[0]), "| ")
		if m := regexp.MustCompile(`^CP-SCR0[2-9]-\d+$`); !m.MatchString(id) {
			continue
		}
		fa, en := strings.TrimSpace(cells[2]), strings.TrimSpace(cells[3])
		if strings.HasPrefix(fa, "—") {
			fa = ""
		}
		rows[id] = entry{FA: fa, EN: en}
	}
	return rows
}

func TestCopyCatalogue(t *testing.T) {
	// E08-S01 AC-5 (FF-18)
	want := blueprintRows(t)
	if len(want) < 80 {
		t.Fatalf("parsed only %d rows from BLUEPRINT §11", len(want))
	}
	got := catalogue()
	for id, w := range want {
		g, ok := got[id]
		if !ok {
			t.Errorf("%s is missing from the catalogue", id)
			continue
		}
		if g != w {
			t.Errorf("%s differs from §11\n got: %+v\nwant: %+v", id, g, w)
		}
	}
	for id := range got {
		if _, ok := want[id]; !ok {
			t.Errorf("%s is in the catalogue but not in §11", id)
		}
	}
	// A Persian line has no Latin digit outside {placeholders} and backticks.
	// An uppercase environment assignment such as TACK_LIVE=1 is a code (§10)
	// and is exempt: CP-SCR05-7 carries one and §11 does not backtick it.
	strip := regexp.MustCompile("\\{[^}]*\\}|`[^`]*`|[A-Z][A-Z_]*=[0-9]+")
	digit := regexp.MustCompile(`[0-9]`)
	for id, e := range got {
		if digit.MatchString(strip.ReplaceAllString(e.FA, "")) {
			t.Errorf("%s: Persian line has a Latin digit: %q", id, e.FA)
		}
	}
}

func TestCopyCatalogue_DetectsLatinDigit(t *testing.T) {
	// E08-S01 AC-5: the digit rule itself fires on a bad line.
	strip := regexp.MustCompile("\\{[^}]*\\}|`[^`]*`|[A-Z][A-Z_]*=[0-9]+")
	digit := regexp.MustCompile(`[0-9]`)
	for line, bad := range map[string]bool{
		"هزینه 12 دلار":           true,
		"هزینه {n} دلار":          false,
		"نسخه `v0.1.0`":           false,
		"اجرای واقعی TACK_LIVE=1": false,
		"سقف ۱۲ نوبت":             false,
	} {
		if got := digit.MatchString(strip.ReplaceAllString(line, "")); got != bad {
			t.Errorf("%q: flagged = %v, want %v", line, got, bad)
		}
	}
}
