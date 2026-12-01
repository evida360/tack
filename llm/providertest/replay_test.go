package providertest

import (
	"slices"
	"testing"
)

func TestSuite_ReplayedPrefixBytes(t *testing.T) {
	// PROVIDERS-10: the second request of a multi-turn case must repeat the first request's system
	// prompt, tools and messages byte for byte, or the provider's prefix cache misses.
	first := `{"model":"m","system":[{"type":"text","text":"S"}],"tools":[{"name":"t"}],"messages":[{"role":"user","content":"hi"}]}`
	for _, c := range []struct {
		label, second string
		want          []string
	}{
		{"same prefix", `{"model":"m","system":[{"type":"text","text":"S"}],"tools":[{"name":"t"}],"messages":[{"role":"user","content":"hi"},{"role":"assistant","content":"a"}]}`, nil},
		{"changed message", `{"model":"m","system":[{"type":"text","text":"S"}],"tools":[{"name":"t"}],"messages":[{"role":"user","content": "hi"},{"role":"assistant","content":"a"}]}`,
			[]string{`c: replayed history: messages[0] = {"role":"user","content": "hi"}, want the first request's {"role":"user","content":"hi"}`}},
		{"changed system", `{"model":"m","system":[{"type":"text","text":"S2"}],"tools":[{"name":"t"}],"messages":[{"role":"user","content":"hi"}]}`,
			[]string{`c: replayed history: system = [{"type":"text","text":"S2"}], want the first request's [{"type":"text","text":"S"}]`}},
		{"lost messages", `{"model":"m","system":[{"type":"text","text":"S"}],"tools":[{"name":"t"}],"messages":[]}`,
			[]string{`c: replayed history: 0 messages, want at least the first request's 1`}},
	} {
		k := &checker{name: "c", rt: &replayer{bodies: [][]byte{[]byte(first), []byte(c.second)}}}
		k.replayedPrefix()
		if !slices.Equal(c.want, k.failures) {
			t.Errorf("%s: failures = %q, want %q", c.label, k.failures, c.want)
		}
	}
}
