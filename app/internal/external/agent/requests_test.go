package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func assistantEvent(id string, in, read, write, out int64, tools ...string) Event {
	var blocks []map[string]any
	for _, tool := range tools {
		blocks = append(blocks, map[string]any{"type": "tool_use", "id": "tu_" + tool, "name": tool, "input": map[string]any{}})
	}
	raw, _ := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{
		"id": id, "model": "claude-haiku-4-5-20251001", "content": blocks,
		"usage": map[string]int64{"input_tokens": in, "cache_read_input_tokens": read, "cache_creation_input_tokens": write, "output_tokens": out},
	}})
	return Event{Type: "assistant", Raw: raw}
}

func resultEvent(toolUseID string, content string, isError bool) Event {
	raw, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"content": []map[string]any{
		{"type": "tool_result", "tool_use_id": toolUseID, "is_error": isError, "content": content},
	}}})
	return Event{Type: "user", Raw: raw}
}

func TestRequestLedgerClassifiesCacheStatePerRequest(t *testing.T) {
	l := NewRequestLedger()
	l.Observe(assistantEvent("m1", 5, 0, 94000, 10))     // resumed turn: nothing read, whole prompt rewritten
	l.Observe(assistantEvent("m1", 5, 0, 94000, 40))     // the same message again with more output
	l.Observe(assistantEvent("m2", 5, 94000, 300, 20))   // reads the previous prompt
	l.Observe(assistantEvent("m3", 5, 40000, 54000, 20)) // partial break
	l.Observe(assistantEvent("m4", 5, 0, 94300, 20))     // full break
	got := l.Requests()
	if len(got) != 4 {
		t.Fatalf("one request per message id, got %d", len(got))
	}
	want := []struct {
		state  string
		prompt int64
		growth int64
		output int64
	}{
		{CacheColdStart, 94005, 0, 40},
		{CacheHit, 94305, 300, 20},
		{CacheBreakPart, 94005, -300, 20},
		{CacheBreakFull, 94305, 300, 20},
	}
	for i, w := range want {
		if got[i].CacheState != w.state || got[i].Prompt != w.prompt || got[i].Growth != w.growth || got[i].Output != w.output {
			t.Errorf("request %d = %+v, want %+v", i+1, got[i], w)
		}
	}
	if got[0].Ordinal != 1 || got[3].Ordinal != 4 {
		t.Fatalf("ordinals must follow arrival order: %+v", got)
	}
}

func TestRequestLedgerCorrelatesToolCallsWithTheirResults(t *testing.T) {
	l := NewRequestLedger()
	clock := time.Unix(100, 0)
	l.now = func() time.Time { return clock }
	l.Observe(assistantEvent("m1", 1, 0, 100, 5, "Read", "Bash"))
	clock = clock.Add(1500 * time.Millisecond)
	l.Observe(resultEvent("tu_Read", strings.Repeat("x", LargeToolResultBytes+1), false))
	l.Observe(resultEvent("tu_Read", "duplicate delivery", false)) // a replayed result changes nothing
	l.Observe(resultEvent("tu_Bash", "ok", true))
	l.Observe(resultEvent("tu_Unknown", "orphan", false)) // the native result is retained without a guessed request
	tools := l.Tools()
	if len(tools) != 3 {
		t.Fatalf("tools = %+v", tools)
	}
	read, bash := tools[0], tools[1]
	if !read.Completed || !read.Large || read.Latency != 1500*time.Millisecond || read.RequestOrdinal != 1 || len(read.ResultSHA256) != 16 {
		t.Fatalf("read = %+v", read)
	}
	if !bash.Completed || !bash.IsError || bash.Large || bash.ResultBytes == 0 {
		t.Fatalf("bash = %+v", bash)
	}
	if orphan := tools[2]; !orphan.Completed || orphan.RequestOrdinal != 0 || orphan.Name != "" {
		t.Fatalf("orphan must remain unresolved: %+v", orphan)
	}
	if l.Requests()[0].ToolCalls != 2 {
		t.Fatalf("the request must know how many calls it made: %+v", l.Requests()[0])
	}
}

func TestRequestLedgerIgnoresWhatItCannotAttribute(t *testing.T) {
	l := NewRequestLedger()
	l.Observe(Event{Type: "assistant", Raw: json.RawMessage(`not json`)})
	l.Observe(assistantEvent("", 1, 2, 3, 4)) // no message id: not a countable request
	l.Observe(Event{Type: "item.completed", Raw: json.RawMessage(`{"type":"item.completed"}`)})
	if len(l.Requests()) != 0 || len(l.Tools()) != 0 {
		t.Fatalf("a Codex stream and unattributable events must leave the ledger empty: %v %v", l.Requests(), l.Tools())
	}
}

// Every consumer reads the typed view DecodeEvent filled; none parses Raw
// again. Raw is corrupted after decoding to prove it.
func TestDecodedEventIsSharedAcrossConsumers(t *testing.T) {
	event := DecodeEvent(assistantEvent("m1", 1, 2, 3, 4, "Bash"))
	event.Raw = json.RawMessage(`not json`)
	ledger := NewRequestLedger()
	ledger.Observe(event)
	meter := NewContextMeter("")
	meter.Observe(event)
	if len(ledger.Requests()) != 1 || len(ledger.Tools()) != 1 || meter.Metrics.NativeRequests == nil || *meter.Metrics.NativeRequests != 1 || meter.Metrics.NativeToolCalls != 1 {
		t.Fatalf("decoded event was not reused: requests=%+v tools=%+v context=%+v", ledger.Requests(), ledger.Tools(), meter.Metrics)
	}

	system := DecodeEvent(Event{Raw: json.RawMessage(`{"type":"system","subtype":"init","model":"claude-haiku-4-5"}`)})
	system.Raw = json.RawMessage(`not json`)
	if model, ok := ObservedModel(system); !ok || model != "claude-haiku-4-5" {
		t.Fatalf("system event decoded again: %q %v", model, ok)
	}
	compact := DecodeEvent(Event{
		Raw: json.RawMessage(`{"type":"system","subtype":"compact_boundary","compact_metadata":{"trigger":"auto","pre_tokens":9}}`),
	})
	compact.Raw = json.RawMessage(`not json`)
	if c, ok := ObservedCompaction(compact); !ok || c.Trigger != "auto" || c.PreTokens == nil || *c.PreTokens != 9 {
		t.Fatalf("compaction decoded again: %+v %v", c, ok)
	}

	item := DecodeEvent(Event{
		Raw: json.RawMessage(`{"type":"item.completed","item":{"id":"i1","type":"command_execution","command":"go test","exit_code":0,"status":"completed"}}`),
	})
	item.Raw = json.RawMessage(`not json`)
	codexMeter := NewContextMeter("")
	codexMeter.Observe(item)
	observed := NewObserver(Codex).Observe(item)
	if codexMeter.Metrics.NativeToolCalls != 1 || len(observed) != 1 || observed[0].Command != "go test" || !observed[0].Succeeded {
		t.Fatalf("Codex item decoded again: meter=%+v observed=%+v", codexMeter.Metrics, observed)
	}
}

// settle mimics the request tracer: every request except the newest is final
// and every completed tool is settled, then both are compacted.
func settle(l *RequestLedger) (requests int) {
	reqs := l.Requests()
	n := max(len(reqs)-1, 0)
	var done []string
	for _, tool := range l.Tools() {
		if tool.Completed {
			done = append(done, tool.ID)
		}
	}
	l.Compact(n, done)
	return n
}

// A replay older than any recent-ID window is still recognized: the ledger
// remembers every settled native ID of the turn, not only the latest 512.
func TestRequestLedgerRejectsReplayBeyondRecentWindow(t *testing.T) {
	l := NewRequestLedger()
	counted := 0
	for i := 0; i < 1500; i++ {
		id := "m" + strconv.Itoa(i)
		l.Observe(assistantEvent(id, 5, 10, 0, 1, "T"+strconv.Itoa(i)))
		l.Observe(resultEvent("tu_T"+strconv.Itoa(i), "ok", false))
		counted += settle(l)
	}
	// The first request and tool arrive again, 1,500 IDs later, with larger
	// counters as a late duplicate would.
	l.Observe(assistantEvent("m0", 5, 10, 0, 999, "T0"))
	l.Observe(resultEvent("tu_T0", "replayed", false))
	l.Observe(assistantEvent("m1500", 5, 10, 0, 1))
	counted += settle(l)
	if counted != 1500 || l.Dedup() != DedupExact {
		t.Fatalf("replayed request counted again: counted=%d dedup=%s", counted, l.Dedup())
	}
	if got := l.Tools(); len(got) != 0 {
		t.Fatalf("replayed tool result re-opened a settled tool: %+v", got)
	}
}

// One message arrives as several partial events; each counter keeps its
// largest value and the message stays one request with one tool call.
func TestRequestLedgerMergesPartialRequestUpdates(t *testing.T) {
	l := NewRequestLedger()
	l.Observe(assistantEvent("m1", 5, 100, 0, 3, "Read"))
	l.Observe(assistantEvent("m1", 5, 100, 20, 9, "Read"))
	l.Observe(assistantEvent("m1", 0, 0, 0, 4))
	got := l.Requests()
	if len(got) != 1 || got[0].Output != 9 || got[0].CacheWrite != 20 || got[0].ToolCalls != 1 || len(l.Tools()) != 1 {
		t.Fatalf("partial updates: %+v tools=%d", got, len(l.Tools()))
	}
}

// A tool whose live record was evicted keeps its call side, so a result that
// arrives later still correlates with its request and latency.
func TestRequestLedgerCorrelatesDelayedResultAfterEviction(t *testing.T) {
	now := time.Unix(0, 0)
	l := NewRequestLedger()
	l.now = func() time.Time { return now }
	l.Observe(assistantEvent("m1", 5, 0, 0, 1, "Slow"))
	for i := 0; i < 10; i++ {
		l.Observe(assistantEvent("m"+strconv.Itoa(i+2), 5, 0, 0, 1, "Fast"+strconv.Itoa(i)))
	}
	if evicted := l.CompactPending(4); len(evicted) != 7 || evicted[0] != "tu_Slow" {
		t.Fatalf("evicted = %v", evicted)
	}
	now = now.Add(3 * time.Second)
	l.Observe(resultEvent("tu_Slow", "late", false))
	var slow *ToolRecord
	for _, tool := range l.Tools() {
		if tool.ID == "tu_Slow" {
			slow = &tool
		}
	}
	if slow == nil || !slow.Completed || slow.RequestOrdinal != 1 || slow.Name != "Slow" || !slow.StartedPreviously || slow.Latency != 3*time.Second {
		t.Fatalf("delayed result lost its call: %+v", slow)
	}
	if size := l.Size(); size.DormantTools != 6 {
		t.Fatalf("dormant calls = %d", size.DormantTools)
	}
}

// A very long stream keeps memory bounded: live records stay constant, the
// remembered IDs stop at nativeIDLimit, and coverage past it reads PARTIAL
// instead of claiming exact deduplication.
func TestRequestLedgerLargeStreamKeepsMemoryBounded(t *testing.T) {
	l := NewRequestLedger()
	total := nativeIDLimit + 2000
	for i := 0; i < total; i++ {
		l.Observe(assistantEvent("m"+strconv.Itoa(i), 1, 0, 0, 1))
		settle(l)
		if size := l.Size(); size.LiveRequests > 1 || size.SeenRequests > nativeIDLimit {
			t.Fatalf("request %d: memory grew: %+v", i, size)
		}
	}
	if l.Dedup() != DedupPartial {
		t.Fatal("coverage past the ID limit reported as exact")
	}
}

// The AEP-28 reviewer turn (Codex 0.174, gpt-5.6-luna). Its exec stream
// reported only the turn total; Codex's own record holds each response.
const aep28Thread = "01a26886-f212-7721-8d33-83ad1ae48ac3"

func aep28CodexHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	dir := filepath.Join(home, "sessions", "2026", "12", "12")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data := readFixture(t, "aep28-codex-rollout-usage.jsonl")
	if err := os.WriteFile(filepath.Join(dir, "rollout-2026-12-12T11-33-24-"+aep28Thread+".jsonl"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestScanRolloutRecordsEachResponseOfAEP28(t *testing.T) {
	scan := scanRollout(strings.NewReader(readFixture(t, "aep28-codex-rollout-usage.jsonl")))
	if len(scan.Requests) != 16 || !scan.RequestsComplete {
		t.Fatalf("requests = %d, complete = %v; the record holds 16 chained responses", len(scan.Requests), scan.RequestsComplete)
	}
	var sum rolloutCounters
	var peak int64
	tools := 0
	for _, r := range scan.Requests {
		if !r.Reconciled || r.Model != "gpt-5.6-luna" || !strings.HasPrefix(r.ResponseID, "resp_") {
			t.Fatalf("request = %+v", r)
		}
		sum, peak, tools = sum.plus(r.Usage), max(peak, r.Usage.Input), tools+r.ToolCalls
	}
	// The exec stream's turn.completed: input 497,762 (cached 457,856), output 3,886 (reasoning 1,711).
	if sum != (rolloutCounters{Input: 497_762, Cached: 457_856, Output: 3_886, Reasoning: 1_711}) {
		t.Fatalf("per-response usage sums to %+v, not the turn total", sum)
	}
	if peak != 37_213 || tools != 15 || scan.Requests[0].ToolCalls != 1 || scan.Requests[15].ToolCalls != 0 {
		t.Fatalf("peak = %d, tools = %d (first %d, last %d)", peak, tools, scan.Requests[0].ToolCalls, scan.Requests[15].ToolCalls)
	}
}

// Records that do not chain into the turn total, or belong to a nested turn,
// are still reported, but never as the whole turn.
func TestScanRolloutNeverCallsBrokenRequestRecordsComplete(t *testing.T) {
	record := func(turn, id string, input, total int64) string {
		return fmt.Sprintf(`{"type":"token_usage_record","payload":{"turn_id":%q,"root_turn_id":"t1","response_id":%q,"model":"m",`+
			`"usage":{"input_tokens":%d,"output_tokens":1},"turn_token_usage":{"input_tokens":%d,"output_tokens":%d}}}`, turn, id, input, total, total/100)
	}
	started := `{"timestamp":"2026-12-12T04:33:25Z","type":"event_msg","payload":{"type":"task_started","turn_id":"t1","root_turn_id":"t1"}}`
	for name, lines := range map[string][]string{
		"gap":    {started, record("t1", "r1", 100, 100), record("t1", "r3", 100, 300)},
		"nested": {started, record("t1", "r1", 100, 100), record("child", "r2", 50, 50)},
	} {
		scan := scanRollout(strings.NewReader(strings.Join(lines, "\n") + "\n"))
		if scan.RequestsComplete || len(scan.Requests) != 2 && name == "gap" || len(scan.Requests) != 1 && name == "nested" {
			t.Fatalf("%s: requests = %+v, complete = %v", name, scan.Requests, scan.RequestsComplete)
		}
	}
}

// The exec stream of AEP-28 plus its record yields one model.request per
// response with final output and the response's own tools, and the turn's
// peak context; the turn total is untouched.
func TestCodexStreamReportsEachResponseFromTheRollout(t *testing.T) {
	var events []Event
	s := &codexStream{homes: []string{aep28CodexHome(t)}, emit: func(e Event) { events = append(events, e) }}
	for _, line := range []string{
		`{"type":"thread.started","thread_id":"` + aep28Thread + `"}`,
		`{"type":"item.completed","item":{"id":"item_1","type":"command_execution","command":"/bin/zsh -lc ls","exit_code":0,"status":"completed","aggregated_output":"x"}}`,
		`{"type":"turn.completed","usage":{"input_tokens":497762,"cached_input_tokens":457856,"cache_write_input_tokens":0,"output_tokens":3886,"reasoning_output_tokens":1711}}`,
	} {
		s.line([]byte(line))
	}
	result, err := s.finish(0, false, nil)
	if err != nil {
		t.Fatalf("finish: %v", err)
	}
	if len(result.Usage) != 1 || result.Usage[0].PeakContext == nil || *result.Usage[0].PeakContext != 37_213 {
		t.Fatalf("usage = %+v, want peak context 37,213", result.Usage)
	}
	if u := result.Usage[0]; *u.UncachedInput != 39_906 || *u.CacheRead != 457_856 || *u.Output != 3_886 {
		t.Fatalf("turn total changed: %+v", u)
	}
	ledger, meter := NewRequestLedger(), NewContextMeter("")
	for _, e := range events {
		ledger.Observe(e)
		meter.Observe(e)
	}
	requests := ledger.Requests()
	if len(requests) != 16 || meter.Metrics.NativeRequests == nil || *meter.Metrics.NativeRequests != 16 {
		t.Fatalf("requests = %d, meter = %v", len(requests), meter.Metrics.NativeRequests)
	}
	var total int64
	tools := 0
	for _, r := range requests {
		if !r.OutputFinal || !r.Reconciled {
			t.Fatalf("request %d = %+v", r.Ordinal, r)
		}
		total += r.Input + r.CacheRead + r.CacheWrite + r.Output
		tools += r.ToolCalls
	}
	if total != 501_648 || tools != 15 || requests[15].Prompt != 37_213 {
		t.Fatalf("total = %d, tools = %d, last prompt = %d", total, tools, requests[15].Prompt)
	}
}

func TestCodexStreamKeepsPeakContextUnknownWithoutCompleteRecords(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "sessions", "2026", "12", "12")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// The record without its usage records, as an older Codex writes it.
	var kept []string
	for _, line := range strings.Split(readFixture(t, "aep28-codex-rollout-usage.jsonl"), "\n") {
		if !strings.Contains(line, `"token_usage_record"`) {
			kept = append(kept, line)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "rollout-x-"+aep28Thread+".jsonl"), []byte(strings.Join(kept, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	var events []Event
	s := &codexStream{homes: []string{home}, emit: func(e Event) { events = append(events, e) }}
	s.line([]byte(`{"type":"thread.started","thread_id":"` + aep28Thread + `"}`))
	s.line([]byte(`{"type":"turn.completed","usage":{"input_tokens":497762,"cached_input_tokens":457856,"output_tokens":3886}}`))
	result, err := s.finish(0, false, nil)
	if err != nil || result.Usage[0].PeakContext != nil {
		t.Fatalf("err = %v, peak = %v; an unknown peak must stay unknown", err, result.Usage[0].PeakContext)
	}
	for _, e := range events {
		if e.Type == "request.observed" {
			t.Fatalf("invented request: %s", e.Raw)
		}
	}
}

// The AEP-28 implementer turn (Claude Code 2.1.332). Its stream events carried
// output 8, 16 and 315 (what had been generated when each event was written);
// the transcript and the terminal report show 139, 302 and 315, 756 in all.
const aep28Session = "a1f3c825-f876-4693-abf3-54deda950835"

func aep28Transcript(id string, output int64, cacheRead, cacheWrite int64) string {
	return fmt.Sprintf(`{"type":"assistant","sessionId":%q,"isSidechain":false,"timestamp":"2026-12-12T04:33:16Z","message":{"id":%q,"model":"claude-sonnet-5-5",`+
		`"usage":{"input_tokens":2,"cache_read_input_tokens":%d,"cache_creation_input_tokens":%d,"output_tokens":%d}}}`+"\n", aep28Session, id, cacheRead, cacheWrite, output)
}

func aep28Assistant(id string, output, cacheRead, cacheWrite int64, tool string) string {
	content := `[]`
	if tool != "" {
		content = `[{"type":"tool_use","id":"toolu_` + id + `","name":"` + tool + `","input":{}}]`
	}
	return fmt.Sprintf(`{"type":"assistant","session_id":%q,"parent_tool_use_id":null,"message":{"id":%q,"model":"claude-sonnet-5-5","content":%s,`+
		`"usage":{"input_tokens":2,"cache_read_input_tokens":%d,"cache_creation_input_tokens":%d,"output_tokens":%d}}}`, aep28Session, id, content, cacheRead, cacheWrite, output)
}

func TestClaudeStreamReportsTheFinalOutputOfEachRequest(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "projects", "-repo-worktree")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, aep28Session+".jsonl")
	appendTo := func(text string) {
		file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if _, err := file.WriteString(text); err != nil {
			t.Fatal(err)
		}
	}
	var events []Event
	ledger := NewRequestLedger()
	settled := map[string]int64{} // output of each request when the next one began
	s := &claudeStream{
		emit: func(e Event) {
			events = append(events, e)
			ledger.Observe(e)
			if e.Type == "assistant" {
				for _, r := range ledger.Requests() {
					if _, ok := settled[r.MessageID]; !ok && r.MessageID != DecodeEvent(e).claude.ID {
						settled[r.MessageID] = r.Output
					}
				}
			}
		},
		transcript: newClaudeTranscript([]string{home}),
		fresh:      true,
	}

	s.line([]byte(`{"type":"system","subtype":"init","session_id":"` + aep28Session + `","claude_code_version":"2.1.332"}`))
	s.line([]byte(aep28Assistant("msg_1", 8, 0, 31_645, "")))
	s.line([]byte(aep28Assistant("msg_1", 8, 0, 31_645, "Bash")))
	// Claude Code writes the finished request, then a half-written line of the next.
	appendTo(aep28Transcript("msg_1", 139, 0, 31_645) + aep28Transcript("msg_1", 139, 0, 31_645) + `{"type":"assistant","sessionId":"` + aep28Session)
	s.line([]byte(aep28Assistant("msg_2", 16, 31_645, 2_863, "Write")))
	appendTo(`","message":{"id":"msg_2"}}` + "\n" + aep28Transcript("msg_2", 302, 31_645, 2_863))
	s.line([]byte(aep28Assistant("msg_3", 315, 34_508, 388, "")))
	appendTo(aep28Transcript("msg_3", 315, 34_508, 388))
	s.line([]byte(`{"type":"result","subtype":"success","session_id":"` + aep28Session + `","result":"done",` +
		`"usage":{"input_tokens":6,"cache_read_input_tokens":66153,"cache_creation_input_tokens":34896,"output_tokens":756},` +
		`"modelUsage":{"claude-sonnet-5-5":{"inputTokens":6,"outputTokens":756,"cacheReadInputTokens":66153,"cacheCreationInputTokens":34896,"costUSD":0.1537713}},"total_cost_usd":0.1537713}`))
	s.reportFinalOutputs(s.completed) // the process exited

	if settled["msg_1"] != 139 || settled["msg_2"] != 302 {
		t.Fatalf("outputs when settled = %v; each request must carry its final output when the next one begins", settled)
	}
	var sum, prompt int64
	for _, r := range ledger.Requests() {
		if !r.OutputFinal {
			t.Fatalf("request %s output %d is not final", r.MessageID, r.Output)
		}
		sum += r.Output
		prompt = max(prompt, r.Prompt)
	}
	if sum != 756 || prompt != 34_898 || *s.result.Usage[0].Output != 756 {
		t.Fatalf("per-request output = %d, peak prompt = %d, turn output = %d", sum, prompt, *s.result.Usage[0].Output)
	}
	finals := 0
	for i, e := range events {
		if e.Seq != i+1 {
			t.Fatalf("event %d has seq %d", i, e.Seq)
		}
		if e.Type == EventRequestFinal {
			finals++
			if !json.Valid(e.Raw) || !strings.Contains(string(e.Raw), `"source":"claude-transcript"`) {
				t.Fatalf("final event = %s", e.Raw)
			}
		}
	}
	if finals != 3 {
		t.Fatalf("final events = %d, want 3", finals)
	}
}

// Without the transcript the streamed counts stay, marked as lower bounds; no
// final count is invented.
func TestClaudeStreamKeepsStreamedOutputWithoutATranscript(t *testing.T) {
	ledger := NewRequestLedger()
	s := &claudeStream{emit: ledger.Observe, transcript: newClaudeTranscript([]string{t.TempDir()})}
	s.line([]byte(`{"type":"system","subtype":"init","session_id":"` + aep28Session + `"}`))
	s.line([]byte(aep28Assistant("msg_1", 8, 0, 31_645, "Bash")))
	s.line([]byte(aep28Assistant("msg_2", 16, 31_645, 2_863, "")))
	s.reportFinalOutputs(true)
	for _, r := range ledger.Requests() {
		if r.OutputFinal || r.Output != map[string]int64{"msg_1": 8, "msg_2": 16}[r.MessageID] {
			t.Fatalf("request = %+v", r)
		}
	}
}

func TestClaudeTranscriptStopsWhenTheFileIsReplaced(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "projects", "p")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, aep28Session+".jsonl")
	if err := os.WriteFile(path, []byte(aep28Transcript("msg_1", 139, 0, 1)+aep28Transcript("msg_2", 302, 1, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	transcript := newClaudeTranscript([]string{home})
	if got := transcript.finalOutputs(aep28Session); got["msg_1"] != 139 || got["msg_2"] != 302 {
		t.Fatalf("outputs = %v", got)
	}
	if err := os.WriteFile(path, []byte(aep28Transcript("msg_9", 1, 0, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := transcript.finalOutputs(aep28Session); got["msg_9"] != 0 || !transcript.failed {
		t.Fatalf("a replaced transcript was read from an old offset: %v", got)
	}
	if got := newClaudeTranscript([]string{home}).finalOutputs("other-session-0001"); len(got) != 0 {
		t.Fatalf("another session's requests: %v", got)
	}
}

// A turn cut off before its result may have stopped its last request mid-way,
// so only the requests before it are reported final.
func TestClaudeStreamNeverCallsACutOffRequestFinal(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "projects", "p")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	transcript := aep28Transcript("msg_1", 139, 0, 31_645) + aep28Transcript("msg_2", 40, 31_645, 2_863)
	if err := os.WriteFile(filepath.Join(dir, aep28Session+".jsonl"), []byte(transcript), 0o600); err != nil {
		t.Fatal(err)
	}
	ledger := NewRequestLedger()
	s := &claudeStream{emit: ledger.Observe, transcript: newClaudeTranscript([]string{home})}
	s.line([]byte(`{"type":"system","subtype":"init","session_id":"` + aep28Session + `"}`))
	s.line([]byte(aep28Assistant("msg_1", 8, 0, 31_645, "Bash")))
	s.line([]byte(aep28Assistant("msg_2", 16, 31_645, 2_863, "")))
	s.reportFinalOutputs(s.completed) // interrupted: no result arrived
	got := map[string]RequestRecord{}
	for _, r := range ledger.Requests() {
		got[r.MessageID] = r
	}
	if !got["msg_1"].OutputFinal || got["msg_1"].Output != 139 || got["msg_2"].OutputFinal || got["msg_2"].Output != 16 {
		t.Fatalf("requests = %+v", got)
	}
}
