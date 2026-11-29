package cli

import (
	"context"
	"flag"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/evida360/tack/eval"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/sandbox"
	"github.com/evida360/tack/tools/coding"
)

const scriptedModel = "scripted"

// evalCommand is the `tack eval` handler.
func evalCommand(args []string, _ io.Reader, stdout, stderr io.Writer, env func(string) string) int {
	cwd, err := os.Getwd()
	if err != nil {
		return configExit(stderr, &configError{Detail: err.Error()})
	}
	return runEval(args, stdout, stderr, env, cwd)
}

// runEval runs `tack eval [--suite dir] [--models a,b] [--reps n] [--all-reps] [--max-usd x] [--out dir] [--config file]`.
// Without TACK_LIVE=1 every model runs on the scripted provider (CP-SCR05-7); with it, a model is
// "scripted" or "<provider>/<model>" from the configuration.
func runEval(args []string, stdout, stderr io.Writer, env func(string) string, cwd string) int {
	return runEvalWith(newOSSandbox, args, stdout, stderr, env, cwd)
}

// runEvalWith is runEval with the sandbox factory of the coding cases supplied by the caller.
func runEvalWith(newSandbox func(context.Context, sandbox.Config) (coding.Sandbox, error), args []string, stdout, stderr io.Writer, env func(string) string, cwd string) int {
	fs := flag.NewFlagSet("eval", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	suite := fs.String("suite", "testdata/eval/v1", "scenario file or directory")
	models := fs.String("models", "", "comma list of models")
	reps := fs.Int("reps", 3, "repetitions per case")
	maxUSD := fs.Float64("max-usd", 0, "cost cap in USD, 0 for none")
	outDir := fs.String("out", "eval-out", "directory for report.json and report.md")
	allReps := fs.Bool("all-reps", false, "run every rep of a case even after one failed")
	configPath := fs.String("config", "", "configuration file")
	if code, done := parseFlags(fs, args, stdout, stderr); done {
		return code
	}
	if fs.NArg() > 0 {
		return configExit(stderr, &configError{Detail: "unexpected argument " + strconv.Quote(fs.Arg(0))})
	}
	if *reps < 1 || *maxUSD < 0 {
		return configExit(stderr, &configError{Detail: "--reps must be at least 1 and --max-usd must not be negative"})
	}
	scenarios, err := eval.Load(*suite)
	if err != nil || len(scenarios) == 0 {
		if err == nil {
			err = &configError{Detail: "no scenarios in " + *suite}
		}
		return configExit(stderr, &configError{Detail: err.Error()})
	}
	targets, scripted, err := evalTargets(*models, env("TACK_LIVE") == "1", *configPath, env, cwd)
	if err != nil {
		return reportLoadError(stderr, err)
	}

	if scripted {
		say(stdout, "CP-SCR05-7", nil)
	}
	capEN, capFA := "∞", "∞"
	if *maxUSD > 0 {
		capEN = strconv.FormatFloat(*maxUSD, 'f', -1, 64)
		decimals := 0
		if i := strings.IndexByte(capEN, '.'); i >= 0 {
			decimals = len(capEN) - i - 1
		}
		capFA = Number(*maxUSD, decimals)
	}
	itoa := strconv.Itoa
	sayFA(stdout, "CP-SCR05-1",
		map[string]string{"cases": itoa(len(scenarios)), "models": itoa(len(targets)), "reps": itoa(*reps), "max": capEN},
		map[string]string{"cases": Digits(itoa(len(scenarios))), "models": Digits(itoa(len(targets))), "reps": Digits(itoa(*reps)), "max": capFA})

	coding := &evalCoding{newSandbox: newSandbox, live: slices.ContainsFunc(targets, func(t eval.Target) bool { return t.Model != scriptedModel })}
	res, err := eval.Run(context.Background(), scenarios, targets, eval.Config{
		Reps: *reps, MaxUSD: *maxUSD, AllReps: *allReps, RunCommand: runEvalCommand, NewCodingTools: coding.tools,
	})
	if err != nil {
		return configExit(stderr, &configError{Detail: err.Error()})
	}
	unsandboxed := coding.unsandboxed()
	if unsandboxed != "" {
		say(stdout, "CP-SCR07-17", map[string]string{"reason": unsandboxed})
	}
	for _, c := range res.Cases {
		if c.Passed {
			say(stdout, "CP-SCR05-2", map[string]string{"case": c.Scenario, "model": c.Target})
		} else {
			say(stdout, "CP-SCR05-3", map[string]string{"case": c.Scenario, "model": c.Target, "reason": c.Reason})
		}
	}
	if res.CapReached {
		sayFA(stdout, "CP-SCR05-4", map[string]string{"done": itoa(res.Done)}, map[string]string{"done": Digits(itoa(res.Done))})
	}
	report := eval.BuildReport(res)
	report.Unsandboxed = unsandboxed
	for _, m := range report.Models {
		costEN, costFA := "?", "?" // an unknown cost is not $0
		if m.CostKnown {
			costEN, costFA = strconv.FormatFloat(m.CostUSD, 'f', 4, 64), Number(m.CostUSD, 4)
		}
		sayFA(stdout, "CP-SCR05-5",
			map[string]string{"passed": itoa(m.Passed), "total": itoa(m.Cases), "cost": costEN},
			map[string]string{"passed": Digits(itoa(m.Passed)), "total": Digits(itoa(m.Cases)), "cost": costFA})
	}
	if err := eval.WriteReport(*outDir, report); err != nil {
		return configExit(stderr, &configError{Detail: err.Error()})
	}
	say(stdout, "CP-SCR05-6", map[string]string{"path": *outDir})
	return 0
}

// evalTargets turns the --models list into eval targets and reports whether any is scripted.
func evalTargets(models string, live bool, configPath string, env func(string) string, cwd string) ([]eval.Target, bool, error) {
	var names []string
	for _, n := range strings.Split(models, ",") {
		if n = strings.TrimSpace(n); n != "" {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		if live {
			return nil, false, &configError{Detail: "--models is required with TACK_LIVE=1"}
		}
		names = []string{scriptedModel}
	}
	var targets []eval.Target
	scripted := false
	for _, name := range names {
		if !live || name == scriptedModel {
			scripted = true
			targets = append(targets, eval.Target{Name: name, Model: scriptedModel, Scripted: true, Provider: func(s eval.Scenario) (llm.Provider, error) {
				p, err := s.ScriptedProvider()
				return p, err
			}})
			continue
		}
		provider, model, ok := strings.Cut(name, "/")
		if !ok || provider == "" || model == "" {
			return nil, false, &configError{Detail: "model " + strconv.Quote(name) + " must be <provider>/<model>"}
		}
		pick := func(k string) string {
			switch k {
			case "TACK_PROVIDER":
				return provider
			case "TACK_MODEL":
				return model
			}
			return env(k)
		}
		s, err := loadSettings(configPath, pick, cwd)
		if err != nil {
			return nil, false, err
		}
		built, err := newProvider(s)
		if err != nil {
			return nil, false, &configError{Detail: err.Error()}
		}
		targets = append(targets, eval.Target{Name: name, Model: s.Model, Effort: s.Effort, IdleTimeout: s.IdleTimeout,
			Provider: func(eval.Scenario) (llm.Provider, error) { return built, nil }})
	}
	return targets, scripted, nil
}
