package agent

import "testing"

// The result Claude Code sent when it reached the cap the runtime gave it
// (Benchmark V1 gate, finding F2, #190): no result text, only a subtype and a
// list of errors.
const budgetResult = `{"type":"result","subtype":"error_max_budget_usd","is_error":true,"terminal_reason":"budget_exhausted","errors":["Reached maximum budget ($0.01)"],"session_id":"s1","total_cost_usd":0.0213,"usage":{"input_tokens":4,"cache_creation_input_tokens":900,"cache_read_input_tokens":1000,"output_tokens":12},"modelUsage":{"claude-sonnet-5-5":{"inputTokens":4,"cacheCreationInputTokens":900,"cacheReadInputTokens":1000,"outputTokens":12,"costUSD":0.0213}}}`

func TestClaudeBudgetStopIsNamedAndKeepsItsUsage(t *testing.T) {
	s := streamed([]string{`{"type":"system","subtype":"init","session_id":"s1"}`, budgetResult})
	if s.result.NativeError != ErrBudgetReached || !RuntimeVerdict(s.result.NativeError) {
		t.Fatalf("error = %q", s.result.NativeError)
	}
	if len(s.result.Usage) != 1 || *s.result.Usage[0].Output != 12 || *s.result.Usage[0].CostUSDEstimate != 0.0213 {
		t.Fatalf("usage = %+v", s.result.Usage)
	}
	// Any other failure keeps its provider text out of the runtime's verdicts.
	other := streamed([]string{`{"type":"result","subtype":"error_during_execution","is_error":true,"result":"provider text"}`})
	if RuntimeVerdict(other.result.NativeError) || other.result.NativeError == ErrBudgetReached {
		t.Fatalf("error = %q", other.result.NativeError)
	}
}
