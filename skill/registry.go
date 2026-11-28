package skill

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/evida360/tack/internal/frontmatter"
)

const pluginManifest = ".claude-plugin/plugin.json"

// Registry holds loaded skills by full name.
type Registry struct {
	fsys   fs.FS
	skills map[string]Skill
	names  []string // sorted full names
}

// Load discovers skills under roots in fsys. A root with
// .claude-plugin/plugin.json is a plugin whose skills are <root>/skills/*/SKILL.md,
// namespaced by the plugin name; any other root holds <root>/*/SKILL.md.
func Load(fsys fs.FS, roots ...string) (*Registry, error) {
	r := &Registry{fsys: fsys, skills: map[string]Skill{}}
	for _, root := range roots {
		if err := r.loadRoot(fsys, root); err != nil {
			return nil, err
		}
	}
	r.names = make([]string, 0, len(r.skills))
	for n := range r.skills {
		r.names = append(r.names, n)
	}
	slices.Sort(r.names)
	return r, nil
}

func (r *Registry) loadRoot(fsys fs.FS, root string) error {
	namespace, isPlugin, err := pluginName(fsys, root)
	if err != nil {
		return err
	}
	dir := root
	if isPlugin {
		dir = path.Join(root, "skills")
	}
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		if isPlugin && errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("skill: read root %q: %w", root, err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		skillDir := path.Join(dir, e.Name())
		raw, err := fs.ReadFile(fsys, path.Join(skillDir, "SKILL.md"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("skill %s: %w", skillDir, err)
		}
		fields, body, err := frontmatter.Parse(raw)
		if err != nil {
			return fmt.Errorf("skill %s: %w", skillDir, err)
		}
		s, err := build(namespace, skillDir, e.Name(), fields, body)
		if err != nil {
			return err
		}
		if _, dup := r.skills[s.FullName()]; dup {
			return fmt.Errorf("skill: duplicate skill %q (in %s)", s.FullName(), skillDir)
		}
		r.skills[s.FullName()] = s
	}
	return nil
}

// pluginName reads root's plugin manifest. isPlugin is false when there is none.
func pluginName(fsys fs.FS, root string) (name string, isPlugin bool, err error) {
	manifest := path.Join(root, pluginManifest)
	raw, err := fs.ReadFile(fsys, manifest)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("skill: read %s: %w", manifest, err)
	}
	var m struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", false, fmt.Errorf("skill: %s: %w", manifest, err)
	}
	if m.Name == "" {
		return "", false, fmt.Errorf("skill: %s: missing name", manifest)
	}
	return m.Name, true, nil
}

// Get returns the skill with the given full name.
func (r *Registry) Get(fullName string) (Skill, bool) {
	s, ok := r.skills[fullName]
	return s, ok
}

// Listing returns one line "- <full name>: <description>" per skill, sorted and
// filtered by allow (empty means all). When the lines do not fit maxChars, the
// ones that do not fit are dropped and a last line "(and N more skills not
// listed)" (CP-SCR10-27) is added; the whole text stays within maxChars where
// that line itself fits.
func (r *Registry) Listing(allow []string, maxChars int) string {
	var lines []string
	for _, n := range r.names {
		if len(allow) == 0 || slices.Contains(allow, n) {
			lines = append(lines, "- "+n+": "+r.skills[n].Description)
		}
	}
	if fits(strings.Join(lines, "\n"), maxChars) {
		return strings.Join(lines, "\n")
	}
	for k := len(lines) - 1; k > 0; k-- {
		out := strings.Join(lines[:k], "\n") + "\n" + overflow(len(lines)-k)
		if fits(out, maxChars) {
			return out
		}
	}
	return overflow(len(lines))
}

func fits(s string, maxChars int) bool { return len([]rune(s)) <= maxChars }

func overflow(n int) string { return "(and " + strconv.Itoa(n) + " more skills not listed)" }
