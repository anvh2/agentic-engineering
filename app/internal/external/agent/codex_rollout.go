package agent

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	CommandTelemetryStream      = "STREAM_COMPLETE"
	CommandTelemetryReconciled  = "RECONCILED"
	CommandTelemetryPartial     = "PARTIAL"
	CommandTelemetryUnavailable = "UNAVAILABLE"
)

const (
	CommandSourceStream  = "stream"
	CommandSourceRollout = "codex-rollout"
)

const EventCommandReconciled = "ae.command.reconciled"

const EventCommandTelemetry = "ae.command.telemetry"

const (
	maxRolloutBytes    = 64 << 20
	maxRolloutLine     = 16 << 20
	maxRolloutBatch    = 256
	unresolvedCommand  = "(command text not recoverable from a dynamic code-mode script)"
	codeModeToolName   = "exec"
	codeModeCommandKey = "exec_command"
)

type RolloutCommand struct {
	CallID       string `json:"call_id"`
	Index        int    `json:"batch_index"`
	Size         int    `json:"batch_size"`
	Command      string `json:"command"`
	CommandKnown bool   `json:"command_known"`
	ExitCode     *int   `json:"exit_code,omitempty"`
	Output       string `json:"output,omitempty"`
}

type RolloutScan struct {
	Found            bool
	Reason           string
	Commands         []RolloutCommand
	Batches          int
	Unresolved       int
	Model, Effort    string
	TurnStarted      time.Time
	Aborted          bool
	Usage            json.RawMessage
	ContextWindow    *int64
	Requests         []RolloutRequest
	RequestsComplete bool
}

type RolloutRequest struct {
	ResponseID string
	Model      string
	Usage      rolloutCounters
	ToolCalls  int
	Reconciled bool
}

type rolloutCounters struct {
	Input      int64 `json:"input_tokens"`
	Cached     int64 `json:"cached_input_tokens"`
	CacheWrite int64 `json:"cache_write_input_tokens"`
	Output     int64 `json:"output_tokens"`
	Reasoning  int64 `json:"reasoning_output_tokens"`
}

func (c rolloutCounters) plus(o rolloutCounters) rolloutCounters {
	return rolloutCounters{
		Input:      c.Input + o.Input,
		Cached:     c.Cached + o.Cached,
		CacheWrite: c.CacheWrite + o.CacheWrite,
		Output:     c.Output + o.Output,
		Reasoning:  c.Reasoning + o.Reasoning,
	}
}

func (c rolloutCounters) valid() bool {
	return c.Input >= 0 && c.Cached >= 0 && c.CacheWrite >= 0 && c.Output >= 0 && c.Reasoning >= 0 && c.Cached+c.CacheWrite <= c.Input
}

var threadIDPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z-]{7,63}$`)

func FindCodexRollout(homes []string, threadID string) (string, bool) {
	if !threadIDPattern.MatchString(threadID) {
		return "", false
	}
	for _, home := range homes {
		if home == "" || !filepath.IsAbs(home) {
			continue
		}
		matches, err := filepath.Glob(filepath.Join(home, "sessions", "*", "*", "*", "rollout-*-"+threadID+".jsonl"))
		if err != nil || len(matches) == 0 {
			continue
		}
		return matches[len(matches)-1], true
	}
	return "", false
}

func CodexHomes(explicit string) []string {
	var homes []string
	for _, home := range []string{explicit, os.Getenv("CODEX_HOME")} {
		if home != "" {
			homes = append(homes, home)
		}
	}
	if user, err := os.UserHomeDir(); err == nil {
		homes = append(homes, filepath.Join(user, ".codex"))
	}
	return homes
}

func ScanCodexRollout(homes []string, threadID string) RolloutScan {
	path, ok := FindCodexRollout(homes, threadID)
	if !ok {
		return RolloutScan{Reason: "no Codex session record was found for this thread"}
	}
	file, err := os.Open(path)
	if err != nil {
		return RolloutScan{Reason: "the Codex session record could not be opened"}
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || info.Size() > maxRolloutBytes {
		return RolloutScan{Reason: "the Codex session record is too large to read"}
	}
	return scanRollout(file)
}

type rolloutLine struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Payload   struct {
		Type       string          `json:"type"`
		Name       string          `json:"name"`
		CallID     string          `json:"call_id"`
		Input      string          `json:"input"`
		Output     json.RawMessage `json:"output"`
		TurnID     string          `json:"turn_id"`
		RootTurnID string          `json:"root_turn_id"`
		Model      string          `json:"model"`
		Effort     string          `json:"effort"`
		Info       struct {
			TotalTokenUsage    json.RawMessage `json:"total_token_usage"`
			ModelContextWindow *int64          `json:"model_context_window"`
		} `json:"info"`
		ResponseID     string           `json:"response_id"`
		Usage          *rolloutCounters `json:"usage"`
		TurnTokenUsage *rolloutCounters `json:"turn_token_usage"`
	} `json:"payload"`
}

type requestRecords struct {
	turnID   string
	requests []RolloutRequest
	total    rolloutCounters
	tools    int
	broken   bool
}

func (r *requestRecords) add(entry rolloutLine) {
	p := entry.Payload
	if p.TurnID != r.turnID {
		r.broken = true
		return
	}
	if p.ResponseID == "" || p.Usage == nil || !p.Usage.valid() {
		r.broken = true
		return
	}
	reconciled := p.TurnTokenUsage != nil && *p.TurnTokenUsage == r.total.plus(*p.Usage)
	if p.TurnTokenUsage != nil {
		r.total = *p.TurnTokenUsage
	}
	r.broken = r.broken || !reconciled
	request := RolloutRequest{
		ResponseID: p.ResponseID,
		Model:      p.Model,
		Usage:      *p.Usage,
		ToolCalls:  r.tools,
		Reconciled: reconciled,
	}
	r.requests = append(r.requests, request)
	r.tools = 0
}

func scanRollout(r io.Reader) RolloutScan {
	scan := RolloutScan{Found: true}
	var model, effort string
	var usage json.RawMessage
	var window *int64
	var started time.Time
	aborted := false
	calls := map[string]string{}
	var order []string
	results := map[string]json.RawMessage{}
	var records requestRecords
	reader := bufio.NewReaderSize(r, 1<<20)
	for {
		line, err := readBoundedLine(reader)
		if len(line) > 0 && bytes.Contains(line, []byte(`"task_started"`)) {
			var entry rolloutLine
			if json.Unmarshal(line, &entry) == nil && entry.Type == "event_msg" && entry.Payload.Type == "task_started" &&
				(entry.Payload.RootTurnID == "" || entry.Payload.RootTurnID == entry.Payload.TurnID) {
				calls, order, results = map[string]string{}, nil, map[string]json.RawMessage{}
				records = requestRecords{turnID: entry.Payload.TurnID}
				model, effort, usage, window = "", "", nil, nil
				aborted = false
				started, _ = time.Parse(time.RFC3339Nano, entry.Timestamp)
			}
		} else if len(line) > 0 && bytes.Contains(line, []byte(`"turn_aborted"`)) {
			var entry rolloutLine
			if json.Unmarshal(line, &entry) == nil && entry.Type == "event_msg" && entry.Payload.Type == "turn_aborted" &&
				(entry.Payload.RootTurnID == "" || entry.Payload.RootTurnID == entry.Payload.TurnID) {
				aborted = true
			}
		} else if len(line) > 0 && bytes.Contains(line, []byte(`"token_count"`)) {
			var entry rolloutLine
			if json.Unmarshal(line, &entry) == nil && entry.Type == "event_msg" && entry.Payload.Type == "token_count" &&
				len(entry.Payload.Info.TotalTokenUsage) > 0 && string(entry.Payload.Info.TotalTokenUsage) != "null" {
				usage = append(json.RawMessage(nil), entry.Payload.Info.TotalTokenUsage...)
			}
			if entry.Type == "event_msg" && entry.Payload.Type == "token_count" && positive(entry.Payload.Info.ModelContextWindow) != nil {
				window = entry.Payload.Info.ModelContextWindow
			}
		} else if len(line) > 0 && bytes.Contains(line, []byte(`"token_usage_record"`)) {
			var entry rolloutLine
			if json.Unmarshal(line, &entry) == nil && entry.Type == "token_usage_record" && records.turnID != "" &&
				(entry.Payload.RootTurnID == "" || entry.Payload.RootTurnID == records.turnID) {
				records.add(entry)
			}
		} else if len(line) > 0 && bytes.Contains(line, []byte(`"turn_context"`)) {
			var entry rolloutLine
			if json.Unmarshal(line, &entry) == nil && entry.Type == "turn_context" &&
				(entry.Payload.RootTurnID == "" || entry.Payload.RootTurnID == entry.Payload.TurnID) {
				model, effort = entry.Payload.Model, entry.Payload.Effort
			}
		} else if len(line) > 0 && bytes.Contains(line, []byte(`"custom_tool_call`)) {
			var entry rolloutLine
			if json.Unmarshal(line, &entry) == nil && entry.Type == "response_item" {
				switch entry.Payload.Type {
				case "custom_tool_call":
					records.tools++
					if entry.Payload.Name == codeModeToolName && entry.Payload.CallID != "" {
						if _, seen := calls[entry.Payload.CallID]; !seen {
							order = append(order, entry.Payload.CallID)
						}
						calls[entry.Payload.CallID] = entry.Payload.Input
					}
				case "custom_tool_call_output":
					results[entry.Payload.CallID] = entry.Payload.Output
				}
			}
		} else if len(line) > 0 && bytes.Contains(line, []byte(`"response_item"`)) && bytes.Contains(line, []byte(`_call"`)) {
			var entry rolloutLine
			if json.Unmarshal(line, &entry) == nil && entry.Type == "response_item" && strings.HasSuffix(entry.Payload.Type, "_call") {
				records.tools++
			}
		}
		if err != nil {
			break
		}
	}
	scan.Model, scan.Effort = model, effort
	scan.TurnStarted, scan.Aborted, scan.Usage, scan.ContextWindow = started, aborted, usage, window
	scan.Requests, scan.RequestsComplete = records.requests, len(records.requests) > 0 && !records.broken
	for _, id := range order {
		scan.Batches++
		commands, reason := resolveBatch(id, calls[id], results[id])
		if reason != "" {
			scan.Unresolved++
			if scan.Reason == "" {
				scan.Reason = reason
			}
		}
		scan.Commands = append(scan.Commands, commands...)
	}
	return scan
}

func readBoundedLine(reader *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		chunk, err := reader.ReadSlice('\n')
		if len(line)+len(chunk) <= maxRolloutLine {
			line = append(line, chunk...)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return line, err
	}
}

var codeModeCall = regexp.MustCompile(`tools\.([A-Za-z_][A-Za-z0-9_]*)\(`)

var codeModeText = regexp.MustCompile(`\btext\(`)

var execCommandArgument = regexp.MustCompile(`^\{\s*cmd\s*:\s*("(?:[^"\\]|\\.)*")`)

type batchResult struct {
	ExitCode *int   `json:"exit_code"`
	Output   string `json:"output"`
}

type settledResult struct {
	Command string `json:"command"`
	Result  struct {
		Status string      `json:"status"`
		Value  batchResult `json:"value"`
	} `json:"result"`
}

type batchSlot struct {
	command   string
	isCommand bool
}

func commandIn(script string) (command string, isCommand bool) {
	loc := codeModeCall.FindAllStringSubmatchIndex(script, -1)
	for _, l := range loc {
		if script[l[2]:l[3]] != codeModeCommandKey {
			continue
		}
		if match := execCommandArgument.FindStringSubmatch(script[l[1]:]); match != nil {
			_ = json.Unmarshal([]byte(match[1]), &command)
		}
		return command, true
	}
	return "", false
}

func slotsByText(script string) []batchSlot {
	starts := codeModeText.FindAllStringIndex(script, -1)
	slots := make([]batchSlot, 0, len(starts))
	for n, start := range starts {
		end := len(script)
		if n+1 < len(starts) {
			end = starts[n+1][0]
		}
		command, isCommand := commandIn(script[start[0]:end])
		slots = append(slots, batchSlot{command: command, isCommand: isCommand})
	}
	return slots
}

func slotsByTool(script string) []batchSlot {
	var slots []batchSlot
	for _, loc := range codeModeCall.FindAllStringSubmatchIndex(script, -1) {
		slot := batchSlot{isCommand: script[loc[2]:loc[3]] == codeModeCommandKey}
		if slot.isCommand {
			if match := execCommandArgument.FindStringSubmatch(script[loc[1]:]); match != nil {
				_ = json.Unmarshal([]byte(match[1]), &slot.command)
			}
		}
		slots = append(slots, slot)
	}
	return slots
}

func resolveBatch(callID, script string, rawOutput json.RawMessage) ([]RolloutCommand, string) {
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(rawOutput, &parts) != nil || len(parts) < 2 {
		return nil, "a code-mode call has no readable results"
	}
	results := parts[1:]
	if len(results) > maxRolloutBatch {
		return nil, "a code-mode call is larger than the supported batch size"
	}
	slots, aligned := slotsByText(script), false
	if aligned = len(slots) == len(results); !aligned {
		slots = slotsByTool(script)
		aligned = len(slots) == len(results)
	}
	var out []RolloutCommand
	for i, part := range results {
		result, ok := decodeResult(part.Text)
		var command string
		isKnown := false
		printed := printedCommand(part.Text)
		switch {
		case printed != "" && (!aligned || slots[i].command == ""):
			command, isKnown = printed, true
		case aligned && !slots[i].isCommand:
			continue
		case aligned && slots[i].command != "":
			command, isKnown = slots[i].command, true
		case aligned:
			command = unresolvedCommand
		case !ok:
			continue
		case i == 0:
			continue
		default:
			command = unresolvedCommand
		}
		if !ok {
			result = batchResult{}
		}
		recorded := RolloutCommand{
			CallID:       callID,
			Index:        i,
			Size:         len(results),
			Command:      command,
			CommandKnown: isKnown,
			ExitCode:     result.ExitCode,
			Output:       result.Output,
		}
		out = append(out, recorded)
	}
	if !aligned && !allKnown(out) {
		return out, "a code-mode script's commands could not be matched to their results"
	}
	return out, ""
}

func allKnown(commands []RolloutCommand) bool {
	for _, c := range commands {
		if !c.CommandKnown {
			return false
		}
	}
	return len(commands) > 0
}

func printedCommand(text string) string {
	var settled settledResult
	if json.Unmarshal([]byte(text), &settled) != nil || settled.Result.Status == "" {
		return ""
	}
	return settled.Command
}

func decodeResult(text string) (batchResult, bool) {
	var settled settledResult
	if json.Unmarshal([]byte(text), &settled) == nil && settled.Result.Status != "" {
		if settled.Result.Status == "fulfilled" {
			return settled.Result.Value, settled.Result.Value.ExitCode != nil
		}
		return batchResult{}, false
	}
	var result batchResult
	if json.Unmarshal([]byte(text), &result) != nil {
		return batchResult{}, false
	}
	return result, true
}

var shellWrapper = regexp.MustCompile(`^\S*(?:ba|z)?sh\s+-[a-z]*c\s+`)

func squashCommand(command string) string {
	command = shellWrapper.ReplaceAllString(strings.TrimSpace(command), "")
	return strings.Map(func(r rune) rune {
		switch r {
		case '\\', '"', '\'', ' ', '\t', '\n', '\r':
			return -1
		}
		return r
	}, command)
}

func MissingCommands(streamed []string, scan RolloutScan) []RolloutCommand {
	left := map[string]int{}
	for _, command := range streamed {
		left[squashCommand(command)]++
	}
	var missing []RolloutCommand
	for _, command := range scan.Commands {
		if command.CommandKnown {
			key := squashCommand(command.Command)
			if left[key] > 0 {
				left[key]--
				continue
			}
		}
		missing = append(missing, command)
	}
	return missing
}

func CommandTelemetryState(scan RolloutScan, added int) string {
	switch {
	case !scan.Found:
		return CommandTelemetryUnavailable
	case scan.Unresolved > 0:
		return CommandTelemetryPartial
	case added > 0:
		return CommandTelemetryReconciled
	}
	return CommandTelemetryStream
}

const maxReconciledOutput = 8 << 10

type commandReconciliation struct {
	Model, Effort    string
	ContextWindow    *int64
	Usage            *Usage
	Missing          []RolloutCommand
	State            string
	Reason           string
	Requests         []RolloutRequest
	RequestsComplete bool
}

type turnScope struct {
	Interrupted bool
	Started     time.Time
}

const recordClockSkew = 2 * time.Second

func (c turnScope) owns(scan RolloutScan) (string, bool) {
	if c.Interrupted && (c.Started.IsZero() || scan.TurnStarted.IsZero() || scan.TurnStarted.Before(c.Started.Add(-recordClockSkew))) {
		return "the Codex session record holds no turn started by this interrupted run", false
	}
	return "", true
}

func reconcileRollout(homes []string, threadID string, streamed []string, scope turnScope) commandReconciliation {
	scan := ScanCodexRollout(homes, threadID)
	if reason, ok := scope.owns(scan); scan.Found && !ok {
		return commandReconciliation{State: CommandTelemetryUnavailable, Reason: reason}
	}
	if scope.Interrupted && scan.Found && !scan.Aborted {
		scan.Unresolved++
		if scan.Reason == "" {
			scan.Reason = "Codex recorded no interruption for the stopped turn"
		}
	}
	missing := MissingCommands(streamed, scan)
	for i := range missing {
		missing[i].Output = boundedText(missing[i].Output, maxReconciledOutput)
	}
	out := commandReconciliation{
		Missing:          missing,
		State:            CommandTelemetryState(scan, len(missing)),
		Model:            scan.Model,
		Effort:           scan.Effort,
		ContextWindow:    scan.ContextWindow,
		Requests:         scan.Requests,
		RequestsComplete: scan.RequestsComplete,
	}
	if scope.Interrupted {
		out.Usage = interruptedUsage(scan)
	}
	if out.State == CommandTelemetryPartial || out.State == CommandTelemetryUnavailable {
		out.Reason = scan.Reason
	}
	return out
}

type InterruptedTurn struct {
	Missing       []RolloutCommand
	State, Reason string
	Usage         *Usage
}

func ReconcileInterruptedTurn(homes []string, threadID string, started time.Time, streamed []string) InterruptedTurn {
	r := reconcileRollout(homes, threadID, streamed, turnScope{Interrupted: true, Started: started})
	return InterruptedTurn{Missing: r.Missing, State: r.State, Reason: r.Reason, Usage: r.Usage}
}

func (c RolloutCommand) Observation() Observation { return reconciledObservation(c) }

func interruptedUsage(scan RolloutScan) *Usage {
	if len(scan.Usage) == 0 {
		return nil
	}
	usage, err := codexUsage(scan.Usage)
	if err != nil {
		return nil
	}
	usage.Partial, usage.Model, usage.ContextWindow = true, scan.Model, scan.ContextWindow
	return &usage
}

func (c RolloutCommand) eventBody() map[string]any {
	body := map[string]any{
		"type": EventCommandReconciled, "source": CommandSourceRollout, "call_id": c.CallID,
		"batch_index": c.Index, "batch_size": c.Size, "command": c.Command,
		"command_known": c.CommandKnown, "output": c.Output,
	}
	if c.ExitCode != nil {
		body["exit_code"] = *c.ExitCode
	}
	return body
}

func (r commandReconciliation) apply(result *TurnResult) {
	result.CommandsReconciled = len(r.Missing)
	result.CommandTelemetry = r.State
	result.CommandTelemetryReason = r.Reason
}

func (s *codexStream) reconcileCommands(scope turnScope) {
	r := reconcileRollout(s.homes, s.result.NativeSessionID, s.streamed, scope)
	for _, observed := range []struct{ kind, key, value string }{
		{"model.observed", "model", r.Model}, {"effort.observed", "effort", r.Effort}} {
		if observed.value == "" {
			continue
		}
		raw, err := json.Marshal(map[string]string{"type": observed.kind, observed.key: observed.value, "source": CommandSourceRollout})
		if err != nil {
			continue
		}
		s.seq++
		if s.emit != nil {
			s.emit(Event{Seq: s.seq, Type: observed.kind, NativeID: s.result.NativeSessionID, Raw: raw})
		}
	}
	if r.Usage != nil && len(s.result.Usage) == 0 {
		s.result.Usage = []Usage{*r.Usage}
	}
	if r.Model != "" {
		for i := range s.result.Usage {
			if s.result.Usage[i].Model == "" {
				s.result.Usage[i].Model = r.Model
			}
		}
	}
	if r.ContextWindow != nil {
		for i := range s.result.Usage {
			if s.result.Usage[i].ContextWindow == nil {
				s.result.Usage[i].ContextWindow = r.ContextWindow
			}
		}
	}
	s.reportRequests(r, scope)
	for _, command := range r.Missing {
		raw, err := json.Marshal(command.eventBody())
		if err != nil {
			continue
		}
		s.seq++
		if s.emit != nil {
			s.emit(Event{
				Seq:      s.seq,
				Type:     EventCommandReconciled,
				NativeID: s.result.NativeSessionID,
				Raw:      redactLine(raw, s.token),
			})
		}
	}
	r.apply(&s.result)
}

func (s *codexStream) reportRequests(r commandReconciliation, scope turnScope) {
	var peak int64
	for i, request := range r.Requests {
		peak = max(peak, request.Usage.Input)
		raw, err := json.Marshal(map[string]any{
			"type": "request.observed", "source": CommandSourceRollout, "id": request.ResponseID, "ordinal": i + 1,
			"model": cmp.Or(request.Model, r.Model), "input": request.Usage.Input, "cached": request.Usage.Cached,
			"cache_write": request.Usage.CacheWrite, "output": request.Usage.Output, "reasoning": request.Usage.Reasoning,
			"reconciled": request.Reconciled, "tool_calls": request.ToolCalls,
		})
		if err != nil {
			continue
		}
		s.seq++
		if s.emit != nil {
			s.emit(Event{Seq: s.seq, Type: "request.observed", NativeID: s.result.NativeSessionID, Raw: raw})
		}
	}
	if !r.RequestsComplete || scope.Interrupted || len(s.result.Usage) != 1 {
		return
	}
	s.result.Usage[0].PeakContext = &peak
}

func boundedText(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return "…" + strings.ToValidUTF8(text[len(text)-limit:], "")
}
