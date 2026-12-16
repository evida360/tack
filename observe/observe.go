// Package observe defines the metrics surface. Hosts bridge it to Prometheus or OpenTelemetry.
package observe

// Label is one metric label.
type Label struct{ Key, Value string }

// Metrics receives counters and observations. Implementations must be safe for concurrent use.
type Metrics interface {
	Add(name string, delta float64, labels ...Label)
	Observe(name string, value float64, labels ...Label)
}

// Nop discards everything.
type Nop struct{}

// Add does nothing.
func (Nop) Add(string, float64, ...Label) {}

// Observe does nothing.
func (Nop) Observe(string, float64, ...Label) {}

// Metric names emitted by tack.
const (
	MetricRuns         = "tack_runs_total"         // labels: outcome (completed|failed), code
	MetricModelCalls   = "tack_model_calls_total"  // labels: provider, model, outcome
	MetricTokens       = "tack_tokens_total"       //nolint:gosec // a metric name, not a credential [E01-S04]; labels: provider, model, kind (input|cache_read|cache_write|output|reasoning)
	MetricCostUSD      = "tack_cost_usd_total"     // labels: provider, model
	MetricToolCalls    = "tack_tool_calls_total"   // labels: tool, outcome (ok|error|denied|blocked)
	MetricRetries      = "tack_retries_total"      // labels: provider, reason
	MetricCompactions  = "tack_compactions_total"  // labels: reason
	MetricModelSeconds = "tack_model_call_seconds" // labels: provider, model
	MetricToolSeconds  = "tack_tool_call_seconds"  // labels: tool
	MetricRunSeconds   = "tack_run_seconds"        // labels: outcome
)
