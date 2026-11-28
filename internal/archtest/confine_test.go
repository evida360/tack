package archtest_test

import (
	"testing"

	"github.com/evida360/tack/internal/archtest"
)

func TestCheckEdges(t *testing.T) {
	// E00-S06 AC-1
	g := archtest.Graph{
		pkg("cmd/tack", "os", m("internal/cli")),
		pkg("eval", m("internal/cli")),
		pkg("examples/runner-seam", m("cmd/tack"), m("."), m("tacktest")),
		pkg("internal/cli", m("examples/callback-seam"), m("eval")),
	}
	assertViolations(t, archtest.CheckEdges(g),
		"R5: eval imports internal/cli",
		"R5: examples/runner-seam imports cmd/tack",
		"R5: internal/cli imports examples/callback-seam")
}

func TestCheckProcesses(t *testing.T) {
	// E00-S06 AC-2
	g := archtest.Graph{
		pkg("internal/loop", "context", "os/exec"),
		pkg("internal/tools/ownedpaths", "os/exec"),
		pkg("internal/tools/coverfloor", "os"),
		pkg("internal/archtest", "os/exec"),
		pkg("tools/coding", "os/exec"),
		pkg("sandbox", "os/exec"),
		pkg("hook/command", "os/exec"),
		pkg("mcpclient", "os/exec"),
		pkg("internal/cli", "os/exec"),
		pkg("tools/web", "os/exec"),
	}
	assertViolations(t, archtest.CheckProcesses(g),
		"R6: internal/loop imports os/exec",
		"R6: tools/web imports os/exec")
}

func TestCheckNetwork(t *testing.T) {
	// E00-S06 AC-3
	const fetch = `package loop

import "net/http"

var c = http.DefaultClient

func get(u string) { http.Get(u) }

var d = &http.Client{Timeout: 5}
`
	files := []archtest.File{
		file("internal/loop/fetch.go", fetch),
		file("internal/loop/fetch_test.go", fetch),
		file("provider/openaichat/provider.go", "package openaichat"+fetch[len("package loop"):]),
		file("llm/providertest/suite.go", "package providertest\n\nimport \"net/http\"\n\nfunc client(rt http.RoundTripper) *http.Client { return &http.Client{Transport: rt} }\n"),
		file("internal/cassette/cassette.go", "package cassette\n\nimport \"net/http\"\n\nfunc (c *C) RoundTrip(r *http.Request) (*http.Response, error) { return c.next.RoundTrip(r) }\n"),
		file("tool/alias.go", "package tool\n\nimport nethttp \"net/http\"\n\nfunc post(u string) { nethttp.Post(u, \"\", nil) }\n"),
		file("tool/plain.go", "package tool\n\nvar c = http.DefaultClient // no net/http import: not the net/http package\n"),
		// Positional fields name no Transport (and go vet rejects unkeyed net/http literals).
		file("tool/positional.go", "package tool\n\nimport \"net/http\"\n\nvar c = http.Client{nil, nil, nil, 0}\n"),
	}
	assertViolations(t, archtest.CheckNetwork(files),
		"R7: HTTP client at internal/loop/fetch.go:5",
		"R7: HTTP client at internal/loop/fetch.go:7",
		"R7: HTTP client at internal/loop/fetch.go:9",
		"R7: HTTP client at tool/alias.go:5",
		"R7: HTTP client at tool/positional.go:5")
}

func TestCheckSessionWrites(t *testing.T) {
	// E00-S06 AC-4
	const body = "\n\nfunc save() error { return st.Append(ctx, id, 7, entries) }\n"
	files := []archtest.File{
		file("compact/summary.go", "package compact"+body),
		file("internal/loop/session.go", "package loop"+body),
		file("session/memstore/memstore.go", "package memstore"+body),
		file("session/filestore/filestore.go", "package filestore"+body),
		file("session/storetest/storetest.go", "package storetest"+body),
		file("session/fork.go", "package session"+body),
		file("compact/summary_test.go", "package compact"+body),
		file("tool/set.go", "package tool\n\nfunc f() { b = b.Append(x) }\n"),
	}
	assertViolations(t, archtest.CheckSessionWrites(files),
		"R8: session entries appended outside internal/loop at compact/summary.go:3")
}
