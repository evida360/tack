// Package providertest is the provider conformance suite of BLUEPRINT Appendix C.12: 27 cases,
// each naming a cassette, an llm.Request and the expected normalized outcome. A provider package
// runs it from a test:
//
//	providertest.Run(t, factory, providertest.Options{Dir: "testdata/cassettes/<family>", Model: "<model id>"})
//
// Each case gives the factory a client whose transport replays <Dir>/<case>.json. The file is
// opened on the first request, so a fake provider that sends none needs no cassette. A case fails
// with messages of the form "<case>: <field> = <got>, want <want>".
//
// Expected event and block kinds use the notation of C.12: kinds in order, "kind+" for one or more
// and "kind*" for zero or more. Kinds a pattern does not name are left out before matching, so
// reasoning or text before a tool call still conforms.
//
// A case that sends a second request built on the first (usage_cache, reasoning_replay) also
// checks that the second request body repeats the first one's system prompt, tools and messages
// byte for byte, since a provider's prefix cache misses on any change (PROVIDERS-10).
//
// error_auth looks for the credentials the provider sent (the headers a cassette redacts, with the
// Authorization scheme removed) in the error text, so a factory should use a distinctive fake key.
package providertest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/evida360/tack/internal/cassette"
	"github.com/evida360/tack/llm"
)

// Factory builds the provider under test on hc. hc's transport replays the case's cassette.
type Factory func(t *testing.T, hc *http.Client) llm.Provider

// Options describe the family under test. A false capability flag skips its cases with t.Skip.
type Options struct {
	Dir           string // cassette directory of the family, e.g. provider/openaichat/testdata/cassettes/openrouter-claude
	Model         string // model id sent in every case
	Reasoning     bool   // cases 13–15
	ServerTools   bool   // case 17
	Images        bool   // case 16
	Cache         bool   // case 10
	ParallelTools bool   // case 5
	CostReported  bool   // case 12
}

// Run runs every case as a subtest named after the case.
func Run(t *testing.T, newProvider Factory, opts Options) {
	for _, c := range cases() {
		t.Run(c.name, func(t *testing.T) {
			skip, failures := runCase(t, c, newProvider, opts)
			if skip != "" {
				t.Skip(skip)
			}
			for _, f := range failures {
				t.Error(f)
			}
		})
	}
}

// runCase runs c and returns why it is skipped, or its mismatches. A cassette failure is the
// only mismatch reported, because it explains the others.
func runCase(t *testing.T, c tcase, newProvider Factory, opts Options) (string, []string) {
	if reason := c.needs.skipReason(opts); reason != "" {
		return reason, nil
	}
	rt := &replayer{path: filepath.Join(opts.Dir, c.name+".json")}
	p := newProvider(t, &http.Client{Transport: rt})
	k := &checker{kind: llm.KindOf(p), rt: rt}
	req := c.req(opts.Model)
	calls := max(c.calls, 1)
	if c.setup != nil {
		k.name = c.name + ": setup call"
		if o := send(t.Context(), p, req); k.want(o.err == nil, "err = %v, want <nil>", o.err) {
			req = c.setup(k, req, o.resp)
		}
		if len(k.failures) > 0 {
			calls = 0 // nothing left to check
		}
	}
	for i := range calls {
		k.name = c.name
		if calls > 1 {
			k.name = fmt.Sprintf("%s: call %d", c.name, i+1)
		}
		k.out, k.e = send(t.Context(), p, req), nil
		k.verify(c)
	}
	if c.setup != nil && len(k.failures) == 0 {
		k.name = c.name
		k.replayedPrefix()
	}
	if _, err := rt.result(); err != nil {
		return "", []string{c.name + ": " + err.Error()}
	}
	return "", k.failures
}

// outcome is what one call returned.
type outcome struct {
	events []llm.StreamEvent
	resp   llm.Response
	err    error
}

// send makes one call and collects its events.
func send(ctx context.Context, p llm.Provider, req llm.Request) outcome {
	var o outcome
	o.resp, o.err = p.Stream(ctx, req, func(ev llm.StreamEvent) { o.events = append(o.events, ev) })
	return o
}

// replayer is the transport of a case's client. It opens the cassette on the first request and
// keeps the credentials the provider sent and the first failure.
type replayer struct {
	path   string
	mu     sync.Mutex
	c      *cassette.Cassette
	keys   []string
	bodies [][]byte // the request bodies sent, in order
	err    error
}

// RoundTrip implements http.RoundTripper.
func (r *replayer) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, name := range []string{"Authorization", "Proxy-Authorization", "X-Api-Key", "Api-Key"} {
		for _, v := range req.Header.Values(name) {
			if _, token, ok := strings.Cut(v, " "); ok {
				v = token // without the scheme, e.g. "Bearer"
			}
			if v != "" {
				r.keys = append(r.keys, v)
			}
		}
	}
	if req.Body != nil {
		body, err := io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, r.keep(err)
		}
		r.bodies = append(r.bodies, body)
		req.Body = io.NopCloser(bytes.NewReader(body))
	}
	if r.c == nil {
		c, err := cassette.New(r.path, cassette.ModeReplay, nil, nil)
		if err != nil {
			if req.Body != nil {
				_ = req.Body.Close()
			}
			return nil, r.keep(err)
		}
		r.c = c
	}
	resp, err := r.c.RoundTrip(req)
	return resp, r.keep(err)
}

// keep records err if it is the first failure, and returns it.
func (r *replayer) keep(err error) error {
	if r.err == nil {
		r.err = err
	}
	return err
}

// result returns the credentials sent so far and the first failure.
func (r *replayer) result() ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.keys, r.err
}

// sent returns the request bodies sent so far.
func (r *replayer) sent() [][]byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.bodies)
}

// replayedPrefix wants the last request body to repeat the first one's system, tools and messages
// byte for byte (PROVIDERS-10). Bodies that are not JSON objects, as a fake provider may send, and
// cases with fewer than two requests are not checked.
func (k *checker) replayedPrefix() {
	bodies := k.rt.sent()
	if len(bodies) < 2 {
		return
	}
	var first, last map[string]json.RawMessage
	if json.Unmarshal(bodies[0], &first) != nil || json.Unmarshal(bodies[len(bodies)-1], &last) != nil {
		return
	}
	for _, field := range []string{"system", "tools"} {
		if want, ok := first[field]; ok && !k.want(bytes.Equal(want, last[field]),
			"replayed history: %s = %s, want the first request's %s", field, last[field], want) {
			return
		}
	}
	var before, after []json.RawMessage
	if json.Unmarshal(first["messages"], &before) != nil || json.Unmarshal(last["messages"], &after) != nil {
		k.want(false, "replayed history: messages is not a JSON array")
		return
	}
	if !k.want(len(after) >= len(before), "replayed history: %d messages, want at least the first request's %d", len(after), len(before)) {
		return
	}
	for i, want := range before {
		if !k.want(bytes.Equal(want, after[i]), "replayed history: messages[%d] = %s, want the first request's %s", i, after[i], want) {
			return
		}
	}
}

// checker collects the mismatches of one case.
type checker struct {
	name     string // the case, and the call when it is not the only one
	kind     string // llm.KindOf the provider
	rt       *replayer
	out      outcome    // the call being checked
	e        *llm.Error // out.err, in cases that expect an error
	failures []string
}

// want records a mismatch unless ok, and returns ok.
func (k *checker) want(ok bool, format string, args ...any) bool {
	if !ok {
		k.failures = append(k.failures, k.name+": "+fmt.Sprintf(format, args...))
	}
	return ok
}

// verify compares the outcome of one call with c.
func (k *checker) verify(c tcase) {
	if c.events != "" {
		kinds := make([]string, len(k.out.events))
		for i, ev := range k.out.events {
			kinds[i] = string(ev.Kind)
		}
		k.match("events", c.events, kinds)
	}
	err := k.out.err
	if len(c.codes) == 0 {
		if k.want(err == nil, "err = %v, want <nil>", err) && c.check != nil {
			c.check(k)
		}
		return
	}
	code := llm.CodeOf(err)
	k.want(slices.Contains(c.codes, code), "CodeOf(err) = %q, want %s", code, orList(c.codes))
	if err != nil && k.want(errors.As(err, &k.e), "error type = %T, want *llm.Error", err) && c.check != nil {
		c.check(k)
	}
}

// match wants kinds, without the kinds pattern does not name, to match pattern.
func (k *checker) match(field, pattern string, kinds []string) {
	named := map[string]bool{}
	var expr, seq strings.Builder
	for _, item := range strings.Fields(pattern) {
		kind := strings.TrimRight(item, "+*")
		named[kind] = true
		expr.WriteString("(" + regexp.QuoteMeta(kind+" ") + ")" + item[len(kind):])
	}
	for _, kind := range kinds {
		if named[kind] {
			seq.WriteString(kind + " ")
		}
	}
	ok, err := regexp.MatchString("^"+expr.String()+"$", seq.String())
	k.want(ok && err == nil, "%s = [%s], want %s", field, runs(kinds), pattern)
}

func (k *checker) stop(want llm.StopReason) {
	got := k.out.resp.StopReason
	k.want(got == want, "StopReason = %q, want %q", got, want)
}

// contains wants the response text to contain one of subs. fold ignores case; subs are then lower case.
func (k *checker) contains(fold bool, subs ...string) {
	text := k.out.resp.Message.Text()
	hay, note := text, ""
	if fold {
		hay, note = strings.ToLower(text), " (any case)"
	}
	ok := slices.ContainsFunc(subs, func(s string) bool { return strings.Contains(hay, s) })
	k.want(ok, "Text = %q, want it to contain %s%s", text, orList(subs), note)
}

// toolUses returns the message's tool uses if there are exactly n.
func (k *checker) toolUses(n int) []llm.ToolUse {
	uses := k.out.resp.Message.ToolUses()
	if !k.want(len(uses) == n, "len(ToolUses) = %d, want %d", len(uses), n) {
		return nil
	}
	return uses
}

// input wants the only tool use's Input to be exactly want.
func (k *checker) input(want string) {
	for _, u := range k.toolUses(1) {
		k.want(string(u.Input) == want, "ToolUse.Input = %q, want %q", u.Input, want)
	}
}

func (k *checker) retryable(want bool) {
	k.want(k.e.Retryable() == want, "Retryable() = %t, want %t", k.e.Retryable(), want)
}

func (k *checker) partial(want bool) {
	k.want(k.e.Partial == want, "Partial = %t, want %t", k.e.Partial, want)
}

// noKey wants no credential the provider sent in the error text.
func (k *checker) noKey() {
	keys, _ := k.rt.result()
	text := k.e.Error()
	k.want(!slices.ContainsFunc(keys, func(key string) bool { return strings.Contains(text, key) }),
		"err.Error() contains the API key the provider sent")
}

// blockKinds returns the kinds of m's blocks in order.
func blockKinds(m llm.Message) []string {
	kinds := make([]string, len(m.Blocks))
	for i, b := range m.Blocks {
		kinds[i] = string(b.Kind)
	}
	return kinds
}

// runs lists kinds with repeats folded, as in "reasoning_delta×3 text_delta".
func runs(kinds []string) string {
	var out []string
	for i := 0; i < len(kinds); {
		j := i + 1
		for j < len(kinds) && kinds[j] == kinds[i] {
			j++
		}
		if j-i > 1 {
			out = append(out, fmt.Sprintf("%s×%d", kinds[i], j-i))
		} else {
			out = append(out, kinds[i])
		}
		i = j
	}
	return strings.Join(out, " ")
}

// orList quotes items and joins them with " or ".
func orList[S ~string](items []S) string {
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = fmt.Sprintf("%q", s)
	}
	return strings.Join(quoted, " or ")
}
