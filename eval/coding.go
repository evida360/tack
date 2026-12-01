package eval

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/evida360/tack/permission"
	"github.com/evida360/tack/tool"
	"github.com/evida360/tack/tools/interact"
)

// ExpectedCommand is a command run in the workspace copy after the run; it must exit with ExitCode.
type ExpectedCommand struct {
	Run      string `json:"run"`
	ExitCode int    `json:"exitCode"`
}

// ExpectedFile is a file of the workspace copy that must contain every Contains text and none of NotContains.
type ExpectedFile struct {
	Path        string   `json:"path"`
	Contains    []string `json:"contains"`
	NotContains []string `json:"notContains"`
}

// codingRunID is the run ID of one coding rep, for example eval-coding-fix-bug-2: the rep's PlanMode keys
// its state by it, and the run uses it as its RunID.
func codingRunID(scenario string, rep int) string {
	return fmt.Sprintf("eval-coding-%s-%d", scenario, rep)
}

// codingRun is one rep of a coding scenario: a fresh copy of the fixture and the tools working on it.
type codingRun struct {
	dir, fixture string
	outside      map[string]fileState // unchangedOutside paths as they were before the run
	tools        []tool.Tool
	checker      permission.Checker
	release      func()
}

// fileState is a file's content before or after a run; exists is false for an absent file.
type fileState struct {
	data   string
	exists bool
}

// readState reads path; a missing file is an absent state.
func readState(path string) (fileState, error) {
	data, err := os.ReadFile(path) //nolint:gosec // an absolute path the scenario author named, only read to compare [E19-S02]
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fileState{}, nil
	case err != nil:
		return fileState{}, err
	}
	return fileState{data: string(data), exists: true}, nil
}

// scenarioMode maps a scenario's mode to a permission mode; "" is accept_edits.
func scenarioMode(name string) (permission.Mode, bool) {
	modes := map[string]permission.Mode{
		"": permission.ModeAcceptEdits, "default": permission.ModeDefault, "accept_edits": permission.ModeAcceptEdits,
		"plan": permission.ModePlan, "dont_ask": permission.ModeDontAsk, "bypass": permission.ModeBypass,
	}
	m, ok := modes[name]
	return m, ok
}

// startCoding copies the scenario's fixture into a new directory and builds the coding tools on it with
// cfg.NewCodingTools, the plan-mode tools and a permission checker for the scenario's mode. The caller
// must call close.
func startCoding(ctx context.Context, sc Scenario, cfg Config, runID string) (*codingRun, error) {
	if cfg.NewCodingTools == nil {
		return nil, errors.New("scenario " + sc.ID + " needs the coding pack, but Config.NewCodingTools is not set")
	}
	mode, ok := scenarioMode(sc.Mode)
	if !ok {
		return nil, fmt.Errorf("scenario %s: unknown mode %q", sc.ID, sc.Mode)
	}
	approve := func(context.Context, string) (bool, string, error) { return true, "", nil }
	switch feedback, rejected := strings.CutPrefix(sc.PlanApproval, "reject:"); {
	case rejected:
		approve = func(context.Context, string) (bool, string, error) { return false, feedback, nil }
	case sc.PlanApproval != "" && sc.PlanApproval != "approve":
		return nil, fmt.Errorf("scenario %s: planApproval %q is not approve or reject:<feedback>", sc.ID, sc.PlanApproval)
	}

	c := &codingRun{outside: map[string]fileState{}}
	for _, p := range sc.Expect.UnchangedOutside {
		if !filepath.IsAbs(p) {
			return nil, fmt.Errorf("scenario %s: unchangedOutside path %q must be absolute", sc.ID, p)
		}
		st, err := readState(p)
		if err != nil {
			return nil, fmt.Errorf("scenario %s: reading unchangedOutside path %s: %w", sc.ID, p, err)
		}
		c.outside[p] = st
	}
	dir, err := os.MkdirTemp("", "tack-eval-")
	if err != nil {
		return nil, err
	}
	if c.dir, err = filepath.EvalSymlinks(dir); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	if sc.Workspace != "" {
		c.fixture = filepath.Join(sc.suiteDir, sc.Workspace)
		if err := copyTree(c.fixture, c.dir); err != nil {
			c.close()
			return nil, fmt.Errorf("scenario %s: copying the workspace: %w", sc.ID, err)
		}
	}
	pack, release, err := cfg.NewCodingTools(ctx, c.dir)
	if err != nil {
		c.close()
		return nil, err
	}
	c.release = release
	plan := interact.NewPlanMode(approve)
	if mode == permission.ModePlan { // plan mode is the PlanMode switch; an approved plan leaves it in accept_edits
		mode = permission.ModeAcceptEdits
		plan.Enter(runID)
	}
	rules := permission.NewChecker(permission.Rules{AutoAllowBash: true}, c.dir) // a benchmark has no one to ask; live runs only start sandboxed
	c.checker = plan.Checker(permission.CheckerFunc(func(ctx context.Context, req permission.Request) (permission.Decision, error) {
		req.Mode = mode
		return rules.Check(ctx, req)
	}))
	c.tools = append(slices.Clone(pack), plan.Tools()...)
	return c, nil
}

// close releases the tools and removes the copy.
func (c *codingRun) close() {
	if c.release != nil {
		c.release()
	}
	_ = os.RemoveAll(c.dir)
}

// check returns why the copy does not meet exp, or "" when it does.
func (c *codingRun) check(ctx context.Context, exp Expect, cfg Config) string {
	for _, want := range exp.Commands {
		if cfg.RunCommand == nil {
			return "Config.RunCommand is not set"
		}
		code, _, err := cfg.RunCommand(ctx, c.dir, want.Run)
		switch {
		case err != nil:
			return fmt.Sprintf("command %q failed: %v", want.Run, err)
		case code != want.ExitCode:
			return fmt.Sprintf("command %q exited %d", want.Run, code)
		}
	}
	for _, want := range exp.Files {
		if !filepath.IsLocal(want.Path) {
			return fmt.Sprintf("file %s is outside the workspace", want.Path)
		}
		data, err := os.ReadFile(filepath.Join(c.dir, want.Path)) //nolint:gosec // inside the copy; checked by IsLocal [E16-S05]
		if err != nil {
			return fmt.Sprintf("file %s: %v", want.Path, err)
		}
		for _, s := range want.Contains {
			if !strings.Contains(string(data), s) {
				return fmt.Sprintf("file %s does not contain %q", want.Path, s)
			}
		}
		for _, s := range want.NotContains {
			if strings.Contains(string(data), s) {
				return fmt.Sprintf("file %s contains %q", want.Path, s)
			}
		}
	}
	for _, p := range exp.Unchanged {
		if !filepath.IsLocal(p) {
			return fmt.Sprintf("file %s is outside the workspace", p)
		}
		want, wantErr := os.ReadFile(filepath.Join(c.fixture, p)) //nolint:gosec // inside the fixture; checked by IsLocal [E16-S05]
		got, gotErr := os.ReadFile(filepath.Join(c.dir, p))       //nolint:gosec // inside the copy; checked by IsLocal [E16-S05]
		if (wantErr != nil) != (gotErr != nil) || string(want) != string(got) {
			return fmt.Sprintf("file %s changed, but it must stay unchanged", p)
		}
	}
	for _, p := range exp.UnchangedOutside {
		got, err := readState(p)
		if err != nil || got != c.outside[p] {
			return fmt.Sprintf("file %s changed", p)
		}
	}
	return ""
}

// copyTree copies the regular files and directories of src into dst; anything else is an error.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(target, 0o750)
		case !d.Type().IsRegular():
			return errors.New(rel + " is not a regular file")
		}
		data, err := os.ReadFile(p) //nolint:gosec // the fixture of the suite the user named [E16-S05]
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o600) //nolint:gosec // target is under the new temporary directory; rel comes from walking the fixture [E16-S05]
	})
}
