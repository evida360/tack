package mcpclient

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evida360/tack"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
)

// e2eServer is the test server ("test" -> tools mcp__test__echo, ...) started through sh, which appends
// the server's pid to the returned file at every (re)start, so a test can count starts.
func e2eServer(t *testing.T) (Server, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	pidfile := filepath.Join(t.TempDir(), "pids")
	return Server{
		Name: "test", Command: "sh", Args: []string{"-c", `echo $$ >> "$PIDFILE"; exec "$0"`, exe},
		Env: []string{"TACK_MCP_TEST_SERVER=1", "PIDFILE=" + pidfile},
	}, pidfile
}

// agentOn builds an Agent whose tools are the manager's and whose model is the scripted provider p.
func agentOn(t *testing.T, m *Manager, p llm.Provider) *tack.Agent {
	t.Helper()
	tools, err := m.Tools(t.Context())
	if err != nil {
		t.Fatalf("Tools() error = %v", err)
	}
	agent, err := tack.New(tack.Config{Provider: p, Model: "scripted", Tools: tools})
	if err != nil {
		t.Fatalf("tack.New() error = %v", err)
	}
	return agent
}

// results returns the tool_result events of c in order.
func results(c *tacktest.Collector) []core.Event {
	var out []core.Event
	for _, ev := range c.Events() {
		if ev.Type == core.EventToolResult {
			out = append(out, ev)
		}
	}
	return out
}

func TestE2E_MCPStdio(t *testing.T) {
	// E11-S03 AC-1: a real subprocess MCP server through the whole agent loop
	srv, pidfile := e2eServer(t)
	m := NewManager([]Server{srv})
	t.Cleanup(func() { _ = m.Close() })

	p := tacktest.NewScriptedProvider(
		tacktest.ToolStep(tacktest.Use("c1", "mcp__test__echo", `{"text":"سلام"}`)),
		tacktest.TextStep("سلام"),
	)
	var c tacktest.Collector
	out, err := agentOn(t, m, p).Run(t.Context(), tack.RunRequest{Input: []llm.Block{llm.TextBlock("سلام را تکرار کن")}}, c.Emit)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if out.Text != "سلام" || out.Turns != 2 || out.ToolCalls != 1 || out.StopReason != core.StopEndTurn {
		t.Fatalf("Outcome = %+v, want the final answer after one tool call", out)
	}
	if rs := results(&c); len(rs) != 1 || rs[0].IsError || !strings.Contains(rs[0].Text, "سلام") || rs[0].Name != "mcp__test__echo" {
		t.Fatalf("tool results = %+v, want the server's echo (wrapped as untrusted, M2-A-3)", rs)
	}
	if got := sentResults(p.Requests()[1]); !strings.Contains(got, "سلام") {
		t.Fatalf("the model was sent %q as the tool result, want the echo", got)
	}
	if n := len(pids(t, pidfile)); n != 1 {
		t.Fatalf("server starts = %d, want 1", n)
	}
	if err := m.Close(); err != nil { // goleak (TestMain) checks that nothing is left after Close
		t.Fatalf("Close() error = %v", err)
	}
}

func TestE2E_MCPServerCrash(t *testing.T) {
	// E11-S03 AC-2: the server dies during a call; the run goes on, the next call reconnects once
	srv, pidfile := e2eServer(t)
	m := NewManager([]Server{srv})
	t.Cleanup(func() { _ = m.Close() })

	p := tacktest.NewScriptedProvider(
		tacktest.ToolStep(tacktest.Use("c1", "mcp__test__crash", `{}`)),
		tacktest.ToolStep(tacktest.Use("c2", "mcp__test__echo", `{"text":"after"}`)),
		tacktest.TextStep("done"),
	)
	var c tacktest.Collector
	out, err := agentOn(t, m, p).Run(t.Context(), tack.RunRequest{Input: []llm.Block{llm.TextBlock("go")}}, c.Emit)
	if err != nil {
		t.Fatalf("Run() error = %v, want the run to continue past the crash", err)
	}
	if out.Text != "done" || out.Turns != 3 || out.ToolCalls != 2 {
		t.Fatalf("Outcome = %+v, want 3 turns, 2 tool calls and the final answer", out)
	}
	rs := results(&c)
	if len(rs) != 2 || !rs[0].IsError || rs[1].IsError || !strings.Contains(rs[1].Text, "after") {
		t.Fatalf("tool results = %+v, want an error result for the crash, then the echo", rs)
	}
	if strings.Contains(rs[0].Text, "exit status") {
		t.Fatalf("the error result leaks process details: %q", rs[0].Text)
	}
	// The crash call may have run, so it reconnected without repeating it (M2-B-2); the next call
	// used the new server: two starts in all.
	if n := len(pids(t, pidfile)); n != 2 {
		t.Fatalf("server starts = %d, want 2 (initial, the crash call's reconnect)", n)
	}
}

func TestE2E_MCPCancel(t *testing.T) {
	// E11-S03 (EC-CONC-02): a run cancelled while an MCP call is in flight ends aborted and leaves no process
	srv, pidfile := e2eServer(t)
	m := NewManager([]Server{srv})
	agent := agentOn(t, m, tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("c1", "mcp__test__hang", `{}`))))

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var c tacktest.Collector
	out, err := agent.Run(ctx, tack.RunRequest{Input: []llm.Block{llm.TextBlock("go")}}, func(ev core.Event) {
		c.Emit(ev)
		if ev.Type == core.EventToolCall {
			cancel() // the call is about to run, or is running
		}
	})
	if f := core.FailureOf(err); f == nil || f.Code != core.FailAborted || out.Failure == nil {
		t.Fatalf("Run() error = %v, want agent_aborted", err)
	}
	if err := m.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	pid := pids(t, pidfile)[0]
	proc, _ := os.FindProcess(pid)
	if err := proc.Signal(signalZero); err == nil {
		t.Fatalf("server process %d still exists after Close", pid)
	}
}

// sentResults returns the text of the tool-result blocks in the messages of req.
func sentResults(req llm.Request) string {
	var sb strings.Builder
	for _, m := range req.Messages {
		for _, b := range m.Blocks {
			if b.ToolResult != nil {
				sb.WriteString(llm.Message{Blocks: b.ToolResult.Content}.Text())
			}
		}
	}
	return sb.String()
}
