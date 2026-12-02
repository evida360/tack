package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

const (
	doctorKeyEnv = "TEST_DOCTOR_KEY"
	doctorModel  = "test-model"
)

// fakeLLM is an OpenAI-compatible server for doctor tests. mode is one of ok, bad_key,
// unknown_model, no_tools. cost, when set, is reported in every usage object.
type fakeLLM struct {
	mode    string
	key     string
	cost    *float64
	srv     *httptest.Server
	toolHit int // requests that carried a tool message (the second model call)

	// The barrier of holdUntil: no request is answered until hold requests have arrived.
	hold    int
	release chan struct{}
	mu      sync.Mutex
	arrived int
}

func newFakeLLM(t *testing.T, mode, key string, cost *float64) *fakeLLM {
	t.Helper()
	f := &fakeLLM{mode: mode, key: key, cost: cost}
	f.srv = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.srv.Close)
	return f
}

// holdUntil makes the server answer no request until n requests have arrived, so n eval cases
// surely run at the same time. Call it before the first request.
func (f *fakeLLM) holdUntil(n int) {
	f.hold, f.release = n, make(chan struct{})
}

// waitTurn counts the request and blocks until the barrier opens; false means the client gave up.
func (f *fakeLLM) waitTurn(r *http.Request) bool {
	f.mu.Lock()
	if f.arrived++; f.arrived == f.hold {
		close(f.release)
	}
	f.mu.Unlock()
	select {
	case <-f.release:
		return true
	case <-r.Context().Done():
		return false
	}
}

func (f *fakeLLM) usage() string {
	u := `{"prompt_tokens":10,"completion_tokens":2`
	if f.cost != nil {
		u += fmt.Sprintf(`,"cost":%v`, *f.cost)
	}
	return u + `}`
}

func (f *fakeLLM) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var req struct {
		Messages []struct {
			Role string `json:"role"`
		} `json:"messages"`
		Tools []json.RawMessage `json:"tools"`
	}
	_ = json.Unmarshal(body, &req)

	// The error bodies echo the key, as a hostile or careless server might (EC-SEC-01).
	switch {
	case f.mode == "bad_key" || r.Header.Get("Authorization") != "Bearer "+f.key:
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"invalid key `+f.key+`"}}`)
		return
	case f.mode == "unknown_model":
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":{"message":"model not found, key `+f.key+`"}}`)
		return
	case f.mode == "unknown_model_400": // OpenRouter style: a 400 that names the model id
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, fmt.Sprintf(`{"error":{"message":"%s is not a valid model ID","code":400}}`, doctorModel))
		return
	case f.mode == "bad_url_path": // the host answers, but not at this path
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, "<html>404 page not found</html>")
		return
	case f.mode == "no_tools_404" && len(req.Tools) > 0: // OpenRouter style: no endpoint supports tools
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":{"code":404,"message":"No endpoints found that support tool use."}}`)
		return
	}
	if f.release != nil && !f.waitTurn(r) {
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	put := func(s string) { _, _ = io.WriteString(w, s) }
	text := func(s string) {
		put(fmt.Sprintf("data: {\"id\":\"g\",\"model\":\"m\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":%q},\"finish_reason\":null}]}\n\n", s))
		put("data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
	}
	hasToolMessage := false
	for _, m := range req.Messages {
		if m.Role == "tool" {
			hasToolMessage = true
		}
	}
	switch {
	case len(req.Tools) == 0:
		text("ok")
	case hasToolMessage:
		f.toolHit++
		text("done")
	case f.mode == "no_tools":
		text(`tack_ping({})`) // a tool call written as text (EC-INT-02)
	default:
		put(`data: {"id":"g","model":"m","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"tack_ping","arguments":"{}"}}]},"finish_reason":null}]}` + "\n\n")
		put(`data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}` + "\n\n")
	}
	put(fmt.Sprintf("data: {\"choices\":[],\"usage\":%s}\n\ndata: [DONE]\n\n", f.usage()))
}

// writeDoctorConfig writes a tack.json for one openai-chat provider "test" at baseURL.
func writeDoctorConfig(t *testing.T, baseURL string) string {
	t.Helper()
	cfg := fmt.Sprintf(`{"providers":{"test":{"wire":"openai-chat","baseURL":%q,"apiKeyEnv":%q,"dialect":"generic"}},`+
		`"default":{"provider":"test","model":%q}}`, baseURL, doctorKeyEnv, doctorModel)
	p := filepath.Join(t.TempDir(), "tack.json")
	if err := os.WriteFile(p, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// doctorRun runs `tack doctor --config <path>` with the given key and returns exit code and output.
func doctorRun(t *testing.T, configPath, key string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	env := func(k string) string {
		if k == doctorKeyEnv {
			return key
		}
		return ""
	}
	code = runDoctor([]string{"--config", configPath}, &out, &errb, env, t.TempDir())
	return code, out.String(), errb.String()
}

// pairPattern matches the catalogue entry id as printed by say: the Persian line, a newline, then
// the English line indented by two spaces. Placeholders match any text.
func pairPattern(id string) *regexp.Regexp {
	e := catalogue()[id]
	ph := regexp.MustCompile(`\\\{[a-z]+\\\}`)
	conv := func(s string) string { return ph.ReplaceAllString(regexp.QuoteMeta(s), `[^\n]+`) }
	return regexp.MustCompile(conv(e.FA) + `\n  ` + conv(e.EN))
}

// assertOrder checks that the entries ids appear in out in that order, and returns the text after the last.
func assertOrder(t *testing.T, out string, ids ...string) {
	t.Helper()
	pos := 0
	for _, id := range ids {
		loc := pairPattern(id).FindStringIndex(out[pos:])
		if loc == nil {
			t.Fatalf("%s not found (in order) in output:\n%s", id, out)
		}
		pos += loc[1]
	}
}

func assertAbsent(t *testing.T, out string, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if pairPattern(id).MatchString(out) {
			t.Errorf("%s must not be in the output:\n%s", id, out)
		}
	}
}

func count(out, id string) int { return len(pairPattern(id).FindAllString(out, -1)) }

func TestE2E5_Doctor(t *testing.T) {
	const key = "doctor-test-key"

	t.Run("ok", func(t *testing.T) {
		// E08-S03 AC-1
		cost := 0.0001
		f := newFakeLLM(t, "ok", key, &cost)
		code, stdout, stderr := doctorRun(t, writeDoctorConfig(t, f.srv.URL), key)
		if code != 0 || stderr != "" {
			t.Fatalf("exit %d stderr %q, want 0 and empty\n%s", code, stderr, stdout)
		}
		assertOrder(t, stdout, "CP-SCR02-1", "CP-SCR02-2", "CP-SCR02-4", "CP-SCR02-6", "CP-SCR02-8", "CP-SCR02-10", "CP-SCR02-12")
		if f.toolHit != 1 {
			t.Errorf("second tool-round request count = %d, want 1", f.toolHit)
		}
	})

	t.Run("bad_key", func(t *testing.T) {
		// E08-S03 AC-2
		f := newFakeLLM(t, "bad_key", key, nil)
		code, stdout, _ := doctorRun(t, writeDoctorConfig(t, f.srv.URL), key)
		if code != 1 {
			t.Fatalf("exit %d, want 1\n%s", code, stdout)
		}
		assertOrder(t, stdout, "CP-SCR02-1", "CP-SCR02-2", "CP-SCR02-4", "CP-SCR02-7", "CP-SCR02-15", "CP-SCR02-15", "CP-SCR02-13")
		if !strings.Contains(stdout, "Check "+doctorKeyEnv+".") {
			t.Errorf("CP-SCR02-7 must name %s:\n%s", doctorKeyEnv, stdout)
		}
		if n := count(stdout, "CP-SCR02-15"); n != 2 {
			t.Errorf("skipped lines = %d, want 2 (model and tool calling)", n)
		}
		assertAbsent(t, stdout, "CP-SCR02-6", "CP-SCR02-8", "CP-SCR02-10", "CP-SCR02-12", "CP-SCR02-14")
	})

	t.Run("unknown_model", func(t *testing.T) {
		// E08-S03 AC-3 (EC-INT-01)
		f := newFakeLLM(t, "unknown_model", key, nil)
		code, stdout, _ := doctorRun(t, writeDoctorConfig(t, f.srv.URL), key)
		if code != 1 {
			t.Fatalf("exit %d, want 1\n%s", code, stdout)
		}
		assertOrder(t, stdout, "CP-SCR02-4", "CP-SCR02-9", "CP-SCR02-15", "CP-SCR02-13")
		if !strings.Contains(stdout, "Model "+doctorModel+" was not found.") {
			t.Errorf("CP-SCR02-9 must name the model:\n%s", stdout)
		}
		assertAbsent(t, stdout, "CP-SCR02-8", "CP-SCR02-10", "CP-SCR02-12", "CP-SCR02-14")
	})

	t.Run("no_tools", func(t *testing.T) {
		// E08-S03 AC-4 (EC-INT-02)
		f := newFakeLLM(t, "no_tools", key, nil)
		code, stdout, _ := doctorRun(t, writeDoctorConfig(t, f.srv.URL), key)
		if code != 1 {
			t.Fatalf("exit %d, want 1\n%s", code, stdout)
		}
		assertOrder(t, stdout, "CP-SCR02-6", "CP-SCR02-8", "CP-SCR02-11", "CP-SCR02-13")
		assertAbsent(t, stdout, "CP-SCR02-10", "CP-SCR02-12", "CP-SCR02-14", "CP-SCR02-15")
	})

	t.Run("bad_url_path", func(t *testing.T) {
		// M-P04 (SURFACE-2): a 404 that does not name the model is a wrong base URL, not credentials
		f := newFakeLLM(t, "bad_url_path", key, nil)
		code, stdout, _ := doctorRun(t, writeDoctorConfig(t, f.srv.URL+"/wrong"), key)
		if code != 1 {
			t.Fatalf("exit %d, want 1\n%s", code, stdout)
		}
		assertOrder(t, stdout, "CP-SCR02-4", "CP-SCR02-5", "CP-SCR02-15", "CP-SCR02-15", "CP-SCR02-13")
		assertAbsent(t, stdout, "CP-SCR02-6", "CP-SCR02-8", "CP-SCR02-9", "CP-SCR02-10", "CP-SCR02-12")
	})

	t.Run("no_tools_404", func(t *testing.T) {
		// M-P04: the model answers, then a 404 on the tool request is the tool-calling line
		f := newFakeLLM(t, "no_tools_404", key, nil)
		code, stdout, _ := doctorRun(t, writeDoctorConfig(t, f.srv.URL), key)
		if code != 1 {
			t.Fatalf("exit %d, want 1\n%s", code, stdout)
		}
		assertOrder(t, stdout, "CP-SCR02-6", "CP-SCR02-8", "CP-SCR02-11", "CP-SCR02-13")
		assertAbsent(t, stdout, "CP-SCR02-9", "CP-SCR02-10", "CP-SCR02-12", "CP-SCR02-15")
	})

	t.Run("unknown_model_400", func(t *testing.T) {
		// M-P04: a 400 that names the model id is "model not found"
		f := newFakeLLM(t, "unknown_model_400", key, nil)
		code, stdout, _ := doctorRun(t, writeDoctorConfig(t, f.srv.URL), key)
		if code != 1 {
			t.Fatalf("exit %d, want 1\n%s", code, stdout)
		}
		assertOrder(t, stdout, "CP-SCR02-4", "CP-SCR02-6", "CP-SCR02-9", "CP-SCR02-15", "CP-SCR02-13")
		assertAbsent(t, stdout, "CP-SCR02-8", "CP-SCR02-10", "CP-SCR02-12", "CP-SCR04-2")
	})

	t.Run("unreachable", func(t *testing.T) {
		// E08-S03 AC-5 (EC-NET-01)
		f := newFakeLLM(t, "ok", key, nil)
		url := f.srv.URL
		f.srv.Close()
		code, stdout, _ := doctorRun(t, writeDoctorConfig(t, url), key)
		if code != 1 {
			t.Fatalf("exit %d, want 1\n%s", code, stdout)
		}
		assertOrder(t, stdout, "CP-SCR02-1", "CP-SCR02-2", "CP-SCR02-5", "CP-SCR02-15", "CP-SCR02-15", "CP-SCR02-15", "CP-SCR02-13")
		if !strings.Contains(stdout, "refused") {
			t.Errorf("CP-SCR02-5 must carry the reason (connection refused):\n%s", stdout)
		}
		if n := count(stdout, "CP-SCR02-15"); n != 3 {
			t.Errorf("skipped lines = %d, want 3 (credentials, model, tool calling)", n)
		}
		assertAbsent(t, stdout, "CP-SCR02-4", "CP-SCR02-6", "CP-SCR02-8")
	})
}
