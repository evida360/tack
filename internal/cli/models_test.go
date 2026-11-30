package cli

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/evida360/tack/models"
)

func runModelsCapture(t *testing.T, client *http.Client, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	code = runModels(args, &out, &errb, client)
	return code, out.String(), errb.String()
}

func TestModels_List(t *testing.T) {
	// E08-S05 AC-5
	code, stdout, stderr := runModelsCapture(t, nil)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	lines := strings.Split(strings.TrimRight(stdout, "\n"), "\n")
	if got, want := strings.Fields(lines[0]), strings.Fields(catalogue()["CP-SCR06-1"].EN); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("header = %q, want the CP-SCR06-1 columns %q", got, want)
	}
	reg, err := models.Default()
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string][]string{}
	for _, l := range lines[1 : len(lines)-2] { // the last two lines are the CP-SCR06-3 hint
		if f := strings.Fields(l); len(f) > 0 {
			rows[f[0]] = f
		}
	}
	for _, p := range reg.Profiles() {
		row, ok := rows[p.ID]
		if !ok {
			t.Errorf("no row for profile %s", p.ID)
			continue
		}
		if len(row) != 11 {
			t.Errorf("row of %s has %d columns, want 11: %v", p.ID, len(row), row)
		}
	}
	if len(rows) != len(reg.Profiles()) {
		t.Errorf("rows = %d, want %d (one per profile)", len(rows), len(reg.Profiles()))
	}
	opus := rows["anthropicmsg/claude-opus-5-5"]
	if len(opus) != 11 || opus[1] != "anthropicmsg" || opus[2] != "claude-opus-5-5*" || opus[3] != "1000000" || opus[10] != "4/20" {
		t.Errorf("opus row = %v, want provider anthropicmsg, match claude-opus-5-5*, context 1000000, price 4/20", opus)
	}
	if !strings.Contains(stdout, catalogue()["CP-SCR06-3"].EN) {
		t.Errorf("output lacks the CP-SCR06-3 hint:\n%s", stdout)
	}
}

// modelsTransport is an http.RoundTripper made of a function.
type modelsTransport func(*http.Request) (*http.Response, error)

func (f modelsTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// fakeRemote answers every request with status and body and records the URL.
func fakeRemote(status int, body string, urls *[]string) *http.Client {
	return &http.Client{Transport: modelsTransport(func(r *http.Request) (*http.Response, error) {
		*urls = append(*urls, r.Method+" "+r.URL.String())
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
}

func TestModels_Remote(t *testing.T) {
	// E08-S05 AC-5 Context (`--provider openrouter --remote`; V-14 stays open: the shape is assumed)
	var urls []string
	body := `{"data":[{"id":"anthropic/claude-sonnet-5-5"},{"id":"google/gemini-3.8-flash"}]}`
	code, stdout, stderr := runModelsCapture(t, fakeRemote(200, body, &urls), "--provider", "openrouter", "--remote")
	if code != 0 || stdout != "anthropic/claude-sonnet-5-5\ngoogle/gemini-3.8-flash\n" {
		t.Errorf("code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	if len(urls) != 1 || urls[0] != "GET https://openrouter.ai/api/v1/models" {
		t.Errorf("requests = %v, want one GET https://openrouter.ai/api/v1/models", urls)
	}

	urls = nil
	code, stdout, stderr = runModelsCapture(t, fakeRemote(503, "down", &urls), "--provider", "openrouter", "--remote")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "openrouter.ai") || !strings.Contains(stderr, "503") {
		t.Errorf("503: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	code, _, stderr = runModelsCapture(t, fakeRemote(200, "not json", &urls), "--provider", "openrouter", "--remote")
	if code != 1 || stderr == "" {
		t.Errorf("bad body: code = %d, stderr = %q", code, stderr)
	}
}

func TestModels_Usage(t *testing.T) {
	// E08-S05 AC-5 (usage errors exit 2, CP-SCR09-3)
	var urls []string
	for _, args := range [][]string{
		{"--remote"},
		{"--provider", "other", "--remote"},
		{"--provider", "openrouter"},
		{"extra"},
		{"--nope"},
	} {
		code, stdout, stderr := runModelsCapture(t, fakeRemote(200, "{}", &urls), args...)
		if code != 2 || stdout != "" || !strings.Contains(stderr, "Bad flag") {
			t.Errorf("%v: code = %d, stdout = %q, stderr = %q", args, code, stdout, stderr)
		}
	}
	if len(urls) != 0 {
		t.Errorf("usage errors made requests: %v", urls)
	}
}

func TestModels_RemoteStripsControl(t *testing.T) {
	// E18-S02 AC-1
	var urls []string
	body := `{"data":[{"id":"a\u001b[31mb"},{"id":"c\nd"},{"id":"\u0007"},{"id":"e\tf\u007fg"}]}`
	code, stdout, stderr := runModelsCapture(t, fakeRemote(200, body, &urls), "--provider", "openrouter", "--remote")
	if code != 0 || stdout != "a[31mb\ncd\nefg\n" || stderr != "" {
		t.Errorf("exit %d stdout %q stderr %q, want 0, %q and empty stderr", code, stdout, stderr, "a[31mb\ncd\nefg\n")
	}
}

func TestModels_RemotePlainUnchanged(t *testing.T) {
	// E18-S02 AC-2
	var urls []string
	body := `{"data":[{"id":"google/gemini-3.8-flash"},{"id":"مدل/نمونه"}]}`
	code, stdout, _ := runModelsCapture(t, fakeRemote(200, body, &urls), "--provider", "openrouter", "--remote")
	if code != 0 || stdout != "google/gemini-3.8-flash\nمدل/نمونه\n" {
		t.Errorf("exit %d stdout %q, want both ids unchanged", code, stdout)
	}
}

func TestModels_RemoteStripsBidi(t *testing.T) {
	// E23-S01 AC-1
	var urls []string
	body := "{\"data\":[{\"id\":\"a\\u202eb\"},{\"id\":\"c\\u2066d\\u2069\"},{\"id\":\"\\u202a\\u202b\\u202c\\u202d\\u2067\\u2068\"}]}"
	code, stdout, stderr := runModelsCapture(t, fakeRemote(200, body, &urls), "--provider", "openrouter", "--remote")
	if code != 0 || stdout != "ab\ncd\n" || stderr != "" {
		t.Errorf("exit %d stdout %q stderr %q, want 0, %q and empty stderr", code, stdout, stderr, "ab\ncd\n")
	}
}

func TestModels_RemoteKeepsJoiners(t *testing.T) {
	// E23-S01 AC-2
	var urls []string
	body := "{\"data\":[{\"id\":\"می\\u200cخواهم\"},{\"id\":\"x\\u200dy\"},{\"id\":\"p\\u200eq\"},{\"id\":\"r\\u200fs\"},{\"id\":\"google/gemini-3.8-flash\"}]}"
	want := "می\u200cخواهم\nx\u200dy\np\u200eq\nr\u200fs\ngoogle/gemini-3.8-flash\n"
	code, stdout, _ := runModelsCapture(t, fakeRemote(200, body, &urls), "--provider", "openrouter", "--remote")
	if code != 0 || stdout != want {
		t.Errorf("exit %d stdout %q, want %q", code, stdout, want)
	}
}
