package observe_test

import (
	"testing"

	"go.uber.org/goleak"

	"github.com/evida360/tack/observe"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestNop(t *testing.T) {
	// E01-S04 AC-3
	var m observe.Metrics = observe.Nop{}
	m.Add("x", 1)
	m.Add("x", 1, observe.Label{Key: "a", Value: "b"}, observe.Label{Key: "c", Value: "d"})
	m.Observe("y", 0.5)
	m.Observe("y", 0.5, observe.Label{Key: "a", Value: "b"})
}

func TestMetricNames(t *testing.T) {
	// E01-S04 AC-4
	tests := []struct{ got, want string }{
		{observe.MetricRuns, "tack_runs_total"},
		{observe.MetricModelCalls, "tack_model_calls_total"},
		{observe.MetricTokens, "tack_tokens_total"},
		{observe.MetricCostUSD, "tack_cost_usd_total"},
		{observe.MetricToolCalls, "tack_tool_calls_total"},
		{observe.MetricRetries, "tack_retries_total"},
		{observe.MetricCompactions, "tack_compactions_total"},
		{observe.MetricModelSeconds, "tack_model_call_seconds"},
		{observe.MetricToolSeconds, "tack_tool_call_seconds"},
		{observe.MetricRunSeconds, "tack_run_seconds"},
	}
	if len(tests) != 10 {
		t.Fatalf("table has %d rows, want 10", len(tests))
	}
	for _, tc := range tests {
		if tc.got != tc.want {
			t.Errorf("metric name = %q, want %q", tc.got, tc.want)
		}
	}
}
