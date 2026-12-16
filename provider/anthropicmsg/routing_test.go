package anthropicmsg

import (
	"encoding/json"
	"testing"
)

// sentBody returns the top-level fields of the only request api received.
func sentBody(t *testing.T, api *fakeAPI) map[string]json.RawMessage {
	t.Helper()
	bodies := api.requests()
	if len(bodies) != 1 {
		t.Fatalf("requests = %d, want 1", len(bodies))
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(bodies[0], &body); err != nil {
		t.Fatalf("request body is not a JSON object: %v", err)
	}
	return body
}

func TestRoutingTopLevel(t *testing.T) {
	// E30-S07 AC-2
	cfg := Config{Name: "or-claude", Routing: json.RawMessage(`{"order":["b"]}`),
		RoutingByModel: map[string]json.RawMessage{"claude-opus-5-5": json.RawMessage(`{"order":["a"]}`)}}
	for _, tc := range []struct {
		name, model, extra, want string
	}{
		{"the model's entry", "claude-opus-5-5", "", `{"order":["a"]}`},
		{"Routing for another model", "claude-sonnet-5-5", "", `{"order":["b"]}`},
		{"Extra wins", "claude-opus-5-5", `{"provider":{"only":["x"]},"service_tier":"auto"}`, `{"only":["x"]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, api := serve(t, cfg, sse(t, "text.sse"))
			req := weatherRequest(tc.model)
			if tc.extra != "" {
				req.Extra = map[string]json.RawMessage{"or-claude": json.RawMessage(tc.extra)}
			}
			call(t, p, req)
			if got := string(sentBody(t, api)["provider"]); got != tc.want {
				t.Errorf("body[provider] = %s, want %s", got, tc.want)
			}
		})
	}
	t.Run("neither", func(t *testing.T) {
		p, api := serve(t, Config{}, sse(t, "text.sse"))
		call(t, p, weatherRequest("claude-opus-5-5"))
		if got, ok := sentBody(t, api)["provider"]; ok {
			t.Errorf("body[provider] = %s, want no provider field", got)
		}
	})
	for _, bad := range []string{`[1]`, `"fast"`, `null`, `{`} {
		if _, err := New(Config{RoutingByModel: map[string]json.RawMessage{"m": json.RawMessage(bad)}}); err == nil {
			t.Errorf("New(RoutingByModel m = %s) = nil error, want one", bad)
		}
		if _, err := New(Config{Routing: json.RawMessage(bad)}); err == nil {
			t.Errorf("New(Routing = %s) = nil error, want one", bad)
		}
	}
}

func TestThinkingDisplayUpdates(t *testing.T) {
	// E30-S07 AC-3: V-23 was partial (OpenRouter accepts "updates", but no thinking came back to show
	// its form), so "updates" stays parked: New refuses it, as any unknown display.
	if _, err := New(Config{ThinkingDisplay: "updates"}); err == nil {
		t.Error(`New(ThinkingDisplay "updates") = nil error, want it refused while parked`)
	}
	for _, ok := range []string{"", "summarized", "omitted"} {
		if _, err := New(Config{ThinkingDisplay: ok}); err != nil {
			t.Errorf("New(ThinkingDisplay %q) = %v, want nil", ok, err)
		}
	}
}
