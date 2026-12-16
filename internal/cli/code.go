package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/evida360/tack"
	"github.com/evida360/tack/checkpoint"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/instructions"
	"github.com/evida360/tack/internal/ids"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/models"
	"github.com/evida360/tack/permission"
	"github.com/evida360/tack/sandbox"
	"github.com/evida360/tack/session"
	"github.com/evida360/tack/session/filestore"
	"github.com/evida360/tack/skill"
	"github.com/evida360/tack/subagent"
	"github.com/evida360/tack/tools/coding"
	"github.com/evida360/tack/tools/interact"
	"github.com/evida360/tack/tools/web"
	"github.com/evida360/tack/workspace"
)

const maxSkillListing = 4000

// webFetchMaxChars caps one web_fetch page in `tack code`: about 5,000 tokens, instead of the loop's
// 50,000-character cut.
const webFetchMaxChars = 20000

// codeIO carries the process seams of `tack code`: Ctrl+C and exit (chatIO), the working directory,
// the environment, the agent loader (given the environment after --provider and --model) and the
// sandbox factory.
type codeIO struct {
	chatIO
	cwd        string
	env        func(string) string
	load       func(env func(string) string) envLoader
	newSandbox func(ctx context.Context, cfg sandbox.Config) (coding.Sandbox, error)
	noticed    func()      // called after a background notice is queued; tests only
	terminal   func() bool // stdin is a terminal, so the project trust question may be asked (M3-C3-2)
	tempDir    string      // the parent of the sandbox's private temp directory; "" is the OS temp directory
}

// codeCommand is the `tack code` handler.
func codeCommand(args []string, stdin io.Reader, stdout, stderr io.Writer, env func(string) string) int {
	cwd, err := os.Getwd()
	if err != nil {
		return configExit(stderr, &configError{Detail: err.Error()})
	}
	sigs := make(chan os.Signal, 2)
	signal.Notify(sigs, os.Interrupt)
	defer signal.Stop(sigs)
	return runCode(args, stdin, stdout, stderr, codeIO{
		chatIO: chatIO{interrupts: sigs, exit: os.Exit}, cwd: cwd, env: env,
		load:       func(e func(string) string) envLoader { return loadAgentEnv(e, cwd) },
		newSandbox: newOSSandbox,
		terminal:   stdinIsTerminal,
	})
}

// stdinIsTerminal reports whether the process's stdin is a terminal.
func stdinIsTerminal() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// newOSSandbox starts the sandbox of this OS (E15-S03).
func newOSSandbox(ctx context.Context, cfg sandbox.Config) (coding.Sandbox, error) {
	sb, err := sandbox.New(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return sb, nil
}

// codeFlags are the flags of `tack code [flags] [prompt]`.
type codeFlags struct {
	config, model, provider, mode, resume, prompt string
	addDirs                                       []string
	cont, noSandbox, print                        bool
}

func parseCodeFlags(args []string) (codeFlags, error) {
	var f codeFlags
	fs := flag.NewFlagSet("code", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&f.config, "config", "", "configuration file")
	fs.StringVar(&f.model, "model", "", "model id")
	fs.StringVar(&f.provider, "provider", "", "provider name")
	fs.StringVar(&f.mode, "mode", "", "permission mode")
	fs.Func("add-dir", "extra workspace directory", func(d string) error { f.addDirs = append(f.addDirs, d); return nil })
	fs.StringVar(&f.resume, "resume", "", "session id to resume")
	fs.BoolVar(&f.cont, "continue", false, "resume the newest session of this project")
	fs.BoolVar(&f.noSandbox, "no-sandbox", false, "do not start a sandbox")
	fs.BoolVar(&f.print, "print", false, "run the prompt once and print the final text")
	if err := fs.Parse(args); err != nil {
		return f, err
	}
	f.prompt = strings.TrimSpace(strings.Join(fs.Args(), " "))
	switch {
	case f.resume != "" && f.cont:
		return f, errors.New("--resume and --continue exclude each other")
	case f.print && f.prompt == "":
		return f, errors.New("--print needs a prompt")
	}
	return f, nil
}

// codeSession is the state of one `tack code` process.
type codeSession struct {
	chat // agent, stdout, sessionID, and the running run's cancel under mu

	sessions    *filestore.Store
	projectDir  string
	tmpDir      string // the sandbox's private temp directory, removed at exit (M3-V-2)
	ws          *workspace.Workspace
	now         func() time.Time
	pol         *policy
	plan        *interact.PlanMode
	tasks       *interact.TaskList
	full        *tack.Agent         // the agent behind chat.agent, for /compact
	stdin       io.Reader           // read by readInput, started at the first read
	inOnce      sync.Once           // starts readInput
	lines       chan string         // the input lines, shared by the REPL and the prompts; closed at the end of input
	stop        chan struct{}       // closed when runCode returns, so readInput stops
	waiting     chan struct{}       // closed by a Ctrl+C while a prompt waits; under mu
	inMu        sync.Mutex          // one prompt at a time
	mode        permission.Mode     // the permission mode; under mu
	checkpoints *checkpoint.Store   // the current session's; under mu
	notices     []map[string]string // queued CP-SCR07-10 values; under mu
	noticed     func()              // codeIO.noticed
	fresh       bool                // the next run is the first of a new session
}

// runCode runs `tack code`. It returns the exit code.
func runCode(args []string, stdin io.Reader, stdout, stderr io.Writer, cio codeIO) int {
	f, err := parseCodeFlags(args)
	if err != nil {
		return configExit(stderr, &configError{Detail: err.Error()})
	}
	env := func(k string) string {
		switch {
		case k == "TACK_MODEL" && f.model != "":
			return f.model
		case k == "TACK_PROVIDER" && f.provider != "":
			return f.provider
		}
		return cio.env(k)
	}
	ae, err := cio.load(env)(f.config)
	if err != nil {
		return reportLoadError(stderr, err)
	}
	s, pack, notes, err := setupCode(f, env, ae, cio, stdin, stdout)
	if err != nil {
		return configExit(stderr, err)
	}
	defer func() { _ = pack.Close() }()
	defer func() {
		if s.tmpDir != "" {
			_ = os.RemoveAll(s.tmpDir)
		}
	}()
	defer close(s.stop)

	info := stdout
	if f.print {
		info = stderr
	}
	shownMode := s.mode
	if s.plan.Active(s.sessionID) {
		shownMode = permission.ModePlan
	}
	say(info, "CP-SCR07-1", map[string]string{"model": ae.Model, "mode": string(shownMode)})
	for _, note := range notes {
		note(info)
	}

	if cio.interrupts != nil {
		done := make(chan struct{})
		var wg sync.WaitGroup
		wg.Go(func() {
			s.watchInterrupts(chatIO{interrupts: cio.interrupts, exit: func(code int) {
				_ = pack.Close()
				if cio.exit != nil {
					cio.exit(code)
				}
			}}, done)
		})
		defer func() { close(done); wg.Wait() }()
	}
	if f.print {
		out, err := s.run(f.prompt, func(core.Event) {})
		if err != nil {
			sayFailure(stderr, err)
			return 1
		}
		_, _ = fmt.Fprintln(stdout, out.Text)
		return 0
	}
	return s.repl(f.prompt)
}

// setupCode builds the session: workspace, settings, mode, session store, sandbox, instructions,
// tools, system prompt and agent. notes are the start lines (sandbox, instructions, resume) to print
// after the banner.
func setupCode(f codeFlags, env func(string) string, ae agentEnv, cio codeIO, stdin io.Reader, stdout io.Writer) (*codeSession, *coding.Pack, []func(io.Writer), error) {
	ctx := context.Background()
	tmpDir, ok := "", false
	defer func() { // a failed setup removes the private temp directory it made; runCode removes it otherwise (M3-V-2)
		if !ok && tmpDir != "" {
			_ = os.RemoveAll(tmpDir)
		}
	}()
	ws, err := workspace.New(cio.cwd, f.addDirs...)
	if err != nil {
		return nil, nil, nil, err
	}
	root := ws.Root()
	configHome := userConfigHome(env)
	if configHome == "" {
		return nil, nil, nil, errors.New("HOME is not set")
	}
	projectDir := projectDirFor(configHome, root)
	items, digest, err := projectTrustItems(root)
	if err != nil {
		return nil, nil, nil, err
	}
	sessions, err := filestore.New(filepath.Join(projectDir, "sessions"))
	if err != nil {
		return nil, nil, nil, err
	}
	s := &codeSession{
		chat: chat{stdout: stdout}, sessions: sessions, projectDir: projectDir, ws: ws,
		now: ae.Now, tasks: interact.NewTaskList(nil), noticed: cio.noticed,
		stdin: stdin, lines: make(chan string), stop: make(chan struct{}),
	}
	var notes []func(io.Writer)
	trusted := len(items) > 0 && s.trusted(items, digest, !f.print && cio.terminal != nil && cio.terminal())
	if len(items) > 0 && !trusted {
		notes = append(notes, func(w io.Writer) { sayItems(w, "CP-SCR07-28", items) })
	}
	// Commands and hooks never see the key variables the configuration names (M3-C2-2, M3-C3-2).
	safeEnv := coding.SafeEnv(os.Environ(), keyEnvNames(f.config, env, cio.cwd)...)
	pol, err := loadPolicy(env, root, trusted, safeEnv, nil)
	if err != nil {
		return nil, nil, nil, err
	}
	s.pol, s.mode = pol, pol.Mode
	s.plan = interact.NewPlanMode(nil) // --print prompts no one: exit_plan_mode reports an error
	if !f.print {
		s.plan = interact.NewPlanMode(s.approvePlan)
	}
	if s.now == nil {
		s.now = time.Now
	}
	if f.mode != "" {
		var ok bool
		if s.mode, ok = permissionModes[f.mode]; !ok {
			return nil, nil, nil, fmt.Errorf("--mode %s is not one of %s", f.mode, modeNames)
		}
	}
	startInPlan := s.mode == permission.ModePlan // plan mode is the PlanMode switch, so exit_plan_mode can leave it
	if startInPlan {
		s.mode = permission.ModeDefault
	}

	switch {
	case f.resume != "":
		if _, err := sessions.Load(ctx, f.resume); err != nil {
			return nil, nil, nil, fmt.Errorf("--resume %s: %w", f.resume, err)
		}
		s.sessionID = f.resume
	case f.cont:
		metas, err := sessions.List(ctx, 1)
		if err != nil {
			return nil, nil, nil, err
		}
		if len(metas) > 0 {
			s.sessionID = metas[0].ID
		}
	}
	if startInPlan { // plan mode is kept per session; a new session gets its ID at the first run (begin)
		s.plan.Enter(s.sessionID)
	}
	if id := s.sessionID; id != "" {
		notes = append(notes, func(w io.Writer) { say(w, "CP-SCR03-8", map[string]string{"id": id}) })
	}

	var sb coding.Sandbox
	cacheDir := "" // the sandbox's per-workspace cache directory (M3-C2-5)
	if !f.noSandbox && pol.Sandbox.Enabled {
		dirs := ws.Dirs()
		if cacheDir = workspaceCache(root); cacheDir != "" {
			dirs = append(dirs, cacheDir)
		}
		// A private temp directory per run instead of the host's /tmp (M3-V-2); runCode removes it.
		if tmpDir, err = os.MkdirTemp(cio.tempDir, "tack-sandbox-"); err != nil {
			return nil, nil, nil, err
		}
		s.tmpDir = tmpDir
		sb, err = cio.newSandbox(ctx, sandbox.Config{WriteDirs: dirs, Network: pol.Sandbox.Network, TempDir: s.tmpDir,
			HidePaths: expandHome(pol.HidePaths, env("HOME"))})
		switch {
		case err == nil:
			pol.setAutoAllowBash(pol.Sandbox.AutoAllow)
			notes = append(notes, func(w io.Writer) { say(w, "CP-SCR07-7", map[string]string{"root": root}) })
		case errors.Is(err, sandbox.ErrUnavailable) && !pol.Sandbox.FailIfUnavailable:
			reason := strings.TrimPrefix(err.Error(), sandbox.ErrUnavailable.Error()+": ")
			notes = append(notes, func(w io.Writer) { say(w, "CP-SCR07-17", map[string]string{"reason": reason}) })
		default:
			return nil, nil, nil, err
		}
	}

	home := env("HOME")
	instr, err := instructions.Load(ctx, instructions.Options{Root: root, Home: home, ConfigDir: filepath.Join(configHome, "tack"),
		Refuse: permission.HiddenPaths(pol.rules, root)}) // imports the Read deny rules cover are refused (M3-V-4)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(instr.Sources) > 0 {
		files := displayPaths(instr.Sources, home, root)
		notes = append(notes, func(w io.Writer) { say(w, "CP-SCR07-9", map[string]string{"files": files}) })
	}

	profiles, err := models.Default()
	if err != nil {
		return nil, nil, nil, err
	}
	// Commands never see the key variables the configuration names (M3-C2-2); in the sandbox the
	// usual caches point into its per-workspace cache directory (M3-C2-5).
	bashEnv := slices.Clone(safeEnv)
	if sb != nil && s.tmpDir != "" {
		bashEnv = append(bashEnv, "TMPDIR="+s.tmpDir)
	}
	if sb != nil && cacheDir != "" {
		bashEnv = append(bashEnv, "XDG_CACHE_HOME="+cacheDir, "GOCACHE="+filepath.Join(cacheDir, "go-build"),
			"npm_config_cache="+filepath.Join(cacheDir, "npm"), "PIP_CACHE_DIR="+filepath.Join(cacheDir, "pip"))
	}
	pack, err := coding.NewPack(coding.Options{
		Workspace: ws, ReadImages: profiles.Lookup(llm.KindOf(ae.Provider), ae.Model).Caps.Vision,
		BeforeWrite: s.beforeWrite, Sandbox: sb, Now: s.now, Env: bashEnv,
		Hidden: permission.HiddenPaths(pol.rules, root), // Grep and Glob skip what the Read deny rules cover (M3-V-1)
	}, s.backgroundDone)
	if err != nil {
		return nil, nil, nil, err
	}
	agent, err := s.newAgent(env, ae, pack, instructions.Render(instr.Sources, home, root), !f.print)
	if err != nil {
		_ = pack.Close()
		return nil, nil, nil, err
	}
	s.agent, s.full = agent, agent
	ok = true
	return s, pack, notes, nil
}

// expandHome makes each "~" or "~/…" path absolute under home; a path starting with "~" without a
// home, and any other relative path, is left out.
func expandHome(paths []string, home string) []string {
	var out []string
	for _, p := range paths {
		switch {
		case p == "~" && home != "":
			out = append(out, home)
		case strings.HasPrefix(p, "~/") && home != "":
			out = append(out, filepath.Join(home, p[2:]))
		case filepath.IsAbs(p):
			out = append(out, p)
		}
	}
	return out
}

// trustFile is the file under a project's directory that records the trust answer for its root.
const trustFile = "trust.json"

// trusted returns the recorded trust answer for the project when it was given for the same items
// (digest, M3-V-5); otherwise it asks CP-SCR07-27 when ask is set and records the answer, yes or no,
// with the digest. Without a valid record and without asking it is false (M3-C3-2). A record that
// cannot be written still answers this start.
func (s *codeSession) trusted(items []string, digest string, ask bool) bool {
	path := filepath.Join(s.projectDir, trustFile)
	var rec struct {
		Trusted bool   `json:"trusted"`
		Items   string `json:"items"` // the digest of the trust-gated items answered for
	}
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &rec) == nil && rec.Items == digest { //nolint:gosec // the project's own record under the user's config directory
		return rec.Trusted
	}
	if !ask {
		return false
	}
	s.inMu.Lock()
	sayItems(s.stdout, "CP-SCR07-27", items)
	answer, ok, _ := s.answer()
	s.inMu.Unlock()
	if !ok {
		return false // the end of input decides nothing for later starts
	}
	rec.Trusted, rec.Items = yes(answer), digest
	if data, err := json.Marshal(rec); err == nil {
		_ = writeFileAtomic(path, append(data, '\n'))
	}
	return rec.Trusted
}

// sayItems prints the CP-SCR07-27 or CP-SCR07-28 line with the trust-gated items in the active locale.
func sayItems(w io.Writer, id string, items []string) {
	fa := map[string]string{itemHooks: "hookها", itemAllow: "قانون\u200cهای اجازه", itemMode: "حالت دسترسی", itemSandbox: "تنظیمات sandbox"}
	faItems := make([]string, len(items))
	for i, item := range items {
		faItems[i] = fa[item]
	}
	if activeLang() == "fa" {
		say(w, id, map[string]string{"items": strings.Join(faItems, listSeparator())})
		return
	}
	say(w, id, map[string]string{"items": strings.Join(items, listSeparator())})
}

// workspaceCache returns the sandbox's cache directory for the workspace root, created:
// <user cache>/tack/sandbox/<12 hex characters of the root's hash>. The whole user cache stays read-only,
// so a command cannot poison caches that builds outside the sandbox trust (M3-C2-5). "" when it
// cannot be made.
func workspaceCache(root string) string {
	cache, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	sum := sha256.Sum256([]byte(root))
	dir := filepath.Join(cache, "tack", "sandbox", hex.EncodeToString(sum[:6]))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	return dir
}

// keyEnvNames returns the variable names the configuration file names for keys (apiKeyEnv and
// authTokenEnv of every provider), sorted by provider; none when the file cannot be read.
func keyEnvNames(configPath string, env func(string) string, cwd string) []string {
	path, data, err := readConfig(configPath, env, cwd)
	if err != nil {
		return nil
	}
	cfg, err := parseConfig(path, data)
	if err != nil {
		return nil
	}
	var out []string
	for _, name := range slices.Sorted(maps.Keys(cfg.Providers)) {
		for _, v := range []string{cfg.Providers[name].APIKeyEnv, cfg.Providers[name].AuthTokenEnv} {
			if v != "" {
				out = append(out, v)
			}
		}
	}
	return out
}

// newAgent builds the agent: the coding pack, the interaction, web and skill tools, the subagents,
// and the coding system prompt. prompts turns on the permission prompt (off in --print, where
// Ask means Deny).
func (s *codeSession) newAgent(env func(string) string, ae agentEnv, pack *coding.Pack, instr string, prompts bool) (*tack.Agent, error) {
	root := s.ws.Root()
	asker := interact.Asker(s.askUser)
	if !prompts { // ask_user reports its no-answer copy
		asker = func(context.Context, []interact.Question) ([]interact.Answer, error) { return nil, io.EOF }
	}
	ask, err := interact.NewAsk(asker)
	if err != nil {
		return nil, err
	}
	fetch, err := web.NewFetch(web.WithMaxChars(webFetchMaxChars))
	if err != nil {
		return nil, err
	}
	tools := append(pack.Tools(), ask)
	tools = append(append(tools, s.plan.Tools()...), s.tasks.Tool(), fetch)
	if key := env("EXA_API_KEY"); key != "" {
		search, err := web.NewSearch(web.NewExa(key))
		if err != nil {
			return nil, err
		}
		tools = append(tools, search)
	}
	fsys := os.DirFS(root)
	var skillRoots []string
	for _, d := range []string{".claude/skills", ".tack/skills"} {
		if _, err := fs.Stat(fsys, d); err == nil {
			skillRoots = append(skillRoots, d)
		}
	}
	listing := ""
	if len(skillRoots) > 0 {
		reg, err := skill.Load(fsys, skillRoots...)
		if err != nil {
			return nil, err
		}
		skillTools, err := reg.Tools(nil)
		if err != nil {
			return nil, err
		}
		tools, listing = append(tools, skillTools...), reg.Listing(nil, maxSkillListing)
	}

	cfg := tack.Config{
		Provider: ae.Provider, Model: ae.Model, Effort: ae.Effort, System: systemPrompt(root, runtime.GOOS, instr, listing),
		Tools: tools, Store: s.sessions, Hooks: s.pol.Hooks, Permissions: s.plan.Checker(permission.CheckerFunc(s.check)), Now: s.now,
	}
	if prompts {
		cfg.Ask = s.askPermission
	}
	// Claude Code's model aliases run on the session's model, so its agent files load on any provider.
	aliases := map[string]string{"sonnet": ae.Model, "opus": ae.Model, "haiku": ae.Model}
	defs, err := subagent.Load(fsys, aliases, ".claude/agents", ".tack/agents")
	if err != nil {
		return nil, err
	}
	if len(defs) > 0 {
		agentTool, err := subagent.NewTool(defs, subagent.FromConfig(cfg), subagent.WithParentTools(cfg.Tools...))
		if err != nil {
			return nil, err
		}
		cfg.Tools = append(cfg.Tools, agentTool)
	}
	return tack.New(cfg)
}

// check applies the settings rules in the session's current permission mode.
func (s *codeSession) check(ctx context.Context, req permission.Request) (permission.Decision, error) {
	s.mu.Lock()
	req.Mode = s.mode
	s.mu.Unlock()
	return s.pol.Check(ctx, req)
}

// beforeWrite snapshots a file into the current session's open checkpoint.
func (s *codeSession) beforeWrite(ctx context.Context, absPath string) error {
	s.mu.Lock()
	cp := s.checkpoints
	s.mu.Unlock()
	if cp == nil {
		return nil
	}
	return cp.BeforeWrite(ctx, absPath)
}

// begin prepares the run of line: it creates the session when there is none, opens its checkpoint
// store, and begins a checkpoint whose Meta seq is the session's last Seq. The first run of a new
// session carries the CP-SCR10-101 reminder.
func (s *codeSession) begin(ctx context.Context, line string) (core.RunRequest, error) {
	req := core.RunRequest{Input: []llm.Block{llm.TextBlock(line)}}
	if s.sessionID == "" {
		id := ids.Random()
		if err := s.sessions.Create(ctx, session.Meta{ID: id, CreatedAt: s.now().UTC()}); err != nil {
			return req, err
		}
		if s.plan.Active("") { // plan mode was entered before the session had an ID
			s.plan.Exit("")
			s.plan.Enter(id)
		}
		s.sessionID, s.fresh = id, true
	}
	snap, err := s.sessions.Load(ctx, s.sessionID)
	if err != nil {
		return req, err
	}
	cp, err := s.openCheckpoints()
	if err != nil {
		return req, err
	}
	if _, err := cp.Begin(line, map[string]string{"seq": strconv.FormatInt(snap.NextSeq-1, 10)}); err != nil {
		return req, err
	}
	req.SessionID = s.sessionID
	if s.fresh {
		req.Reminder, s.fresh = envReminder(s.now(), s.ws.Root()), false
	}
	return req, nil
}

// openCheckpoints returns the current session's checkpoint store, opened at the first use; nil
// while there is no session.
func (s *codeSession) openCheckpoints() (*checkpoint.Store, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.checkpoints == nil && s.sessionID != "" {
		cp, err := checkpoint.Open(filepath.Join(s.projectDir, "checkpoints", s.sessionID), s.ws, s.now)
		if err != nil {
			return nil, err
		}
		s.checkpoints = cp
	}
	return s.checkpoints, nil
}

// watchInterrupts is chat's, with prompts: a Ctrl+C makes the waiting prompt return as a refusal and
// cancels the running run; a Ctrl+C with neither exits.
func (s *codeSession) watchInterrupts(ci chatIO, done <-chan struct{}) {
	for {
		select {
		case <-done:
			return
		case <-ci.interrupts:
			s.mu.Lock()
			cancel, waiting := s.cancel, s.waiting
			s.cancel, s.waiting = nil, nil
			s.mu.Unlock()
			if waiting != nil {
				close(waiting)
			}
			switch {
			case cancel != nil:
				cancel()
			case waiting == nil && ci.exit != nil:
				ci.exit(exitInterrupted)
			}
		}
	}
}

// cancellable returns a context that Ctrl+C cancels until done is called.
func (s *codeSession) cancellable() (context.Context, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.cancel = cancel
	s.mu.Unlock()
	return ctx, func() {
		s.mu.Lock()
		s.cancel = nil
		s.mu.Unlock()
		cancel()
	}
}

// run runs one prompt; Ctrl+C cancels it.
func (s *codeSession) run(line string, emit core.Emit) (core.Outcome, error) {
	ctx, done := s.cancellable()
	defer done()
	req, err := s.begin(ctx, line)
	if err != nil {
		return core.Outcome{}, err
	}
	return s.agent.Run(ctx, req, emit)
}

// repl runs prompt (when given), then reads lines until /exit or the end of input. Background
// notices print before each prompt, and during a run whenever a line has ended.
func (s *codeSession) repl(prompt string) int {
	p := &eventPrinter{w: s.stdout}
	emit := func(ev core.Event) {
		p.emit(ev)
		if !p.midLine {
			s.printNotices()
		}
	}
	if prompt != "" {
		p.finish(s.run(prompt, emit))
	}
	for {
		s.printNotices()
		_, _ = io.WriteString(s.stdout, catalog()["CP-SCR03-2"].EN+" ")
		switch line, ok := s.readLine(); {
		case !ok:
			return 0
		case line == "":
		case strings.HasPrefix(line, "/"):
			if s.slash(line) {
				return 0
			}
		default:
			p.finish(s.run(line, emit))
		}
	}
}
