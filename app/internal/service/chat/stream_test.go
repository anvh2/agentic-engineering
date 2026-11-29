package chat

import "testing"

func TestChatStreamNativeUsage(t *testing.T) {
	for _, tc := range []struct {
		name, line                 string
		wantIn, wantOut, wantCache int64
	}{
		{
			"Claude",
			`{"type":"result","result":"done","usage":{"input_tokens":128,"output_tokens":32,"cache_read_input_tokens":60,"cache_creation_input_tokens":7}}`,
			128,
			32,
			60,
		},
		{
			"Codex",
			`{"type":"turn.completed","usage":{"input_tokens":300,"output_tokens":45,"cached_input_tokens":250}}`,
			300,
			45,
			250,
		},
	} {
		stream := &chatStream{name: tc.name}
		stream.line([]byte(tc.line))
		if stream.usage == nil || stream.usage.InputTokens != tc.wantIn || stream.usage.OutputTokens != tc.wantOut || stream.usage.CacheReadTokens != tc.wantCache {
			t.Errorf("%s usage=%+v", tc.name, stream.usage)
		}
	}
}

func TestClaudeModelUsageAggregatesInvocation(t *testing.T) {
	stream := &chatStream{name: "Claude"}
	event := `{"type":"result","usage":{"input_tokens":2,"output_tokens":1},"modelUsage":{"claude-one":{"inputTokens":10,"outputTokens":20,"cacheReadInputTokens":100,"cacheCreationInputTokens":5},"claude-two":{"inputTokens":30,"outputTokens":40,"cacheReadInputTokens":200,"cacheCreationInputTokens":6}}}`
	stream.line([]byte(event))
	if stream.usage == nil {
		t.Fatal("missing Claude invocation usage")
	}
	got := stream.usage
	if got.Scope != "invocation" || got.InputTokens != 40 || got.OutputTokens != 60 || got.CacheReadTokens != 300 || got.CacheWriteTokens != 11 {
		t.Fatalf("wrong invocation totals: %+v", got)
	}
}
