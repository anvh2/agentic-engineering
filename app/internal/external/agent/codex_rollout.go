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

// Codex "code mode" runs several shell commands inside one native tool call
// (a JavaScript snippet calling tools.exec_command repeatedly). `codex exec
// --json` reports such a call as ONE command_execution item that carries only
// the first command, so every later command and its exit code is missing from
// the stream. Codex does record each command's result in its own session
// rollout. This file reads that rollout, never guesses: a batch whose commands
// cannot be matched to their results is reported as unresolved, not invented.

// Command telemetry states recorded for a Codex turn.
const (
	// CommandTelemetryStream means the rollout showed no command the stream
	// missed, so the stream alone was complete.
	CommandTelemetryStream = "STREAM_COMPLETE"
	// CommandTelemetryReconciled means commands the stream missed were added
	// from the rollout.
	CommandTelemetryReconciled = "RECONCILED"
	// CommandTelemetryPartial means some batch could not be resolved; its
	// results are reported without command text, or not at all.
	CommandTelemetryPartial = "PARTIAL"
	// CommandTelemetryUnavailable means the rollout could not be read, so
	// commands inside batched calls cannot be ruled out.
	CommandTelemetryUnavailable = "UNAVAILABLE"
)

// CommandSourceStream and CommandSourceRollout say where an observed command,
// or a request's usage, came from, so evidence never presents a reconciled
// figure as a stream event.
const (
	CommandSourceStream  = "stream"
	CommandSourceRollout = "codex-rollout"
)

// EventCommandReconciled is the synthetic event type carrying one command
// recovered from the rollout. It travels the same path as a native event.
const EventCommandReconciled = "ae.command.reconciled"

// EventCommandTelemetry is the synthetic event type carrying the turn's
// command telemetry state.
const EventCommandTelemetry = "ae.command.telemetry"

const (
	maxRolloutBytes    = 64 << 20
	maxRolloutLine     = 16 << 20
	maxRolloutBatch    = 256
	unresolvedCommand  = "(command text not recoverable from a dynamic code-mode script)"
	codeModeToolName   = "exec"
	codeModeCommandKey = "exec_command"
)

// RolloutCommand is one command a code-mode call ran, with the result Codex
// recorded for it.
type RolloutCommand struct {
	CallID string `json:"call_id"`
	// Index is the command's position in its batch; Size is the batch's size.
	Index int `json:"batch_index"`
	Size  int `json:"batch_size"`
	// Command is empty only when CommandKnown is false.
	Command      string `json:"command"`
	CommandKnown bool   `json:"command_known"`
	// ExitCode is nil for a command that had not finished when it was recorded.
	ExitCode *int   `json:"exit_code,omitempty"`
	Output   string `json:"output,omitempty"`
}

// RolloutScan is the outcome of reading one thread's rollout.
type RolloutScan struct {
	Found bool
	// Reason explains Found == false or an unresolved batch.
	Reason     string
	Commands   []RolloutCommand
	Batches    int
	Unresolved int
	// Model and Effort are what Codex recorded for the latest top-level turn
	// (its turn_context). Empty when the record names none.
	Model, Effort string
	// TurnStarted is when Codex recorded the latest top-level turn starting
	// (zero when the record carries no timestamp), and Aborted whether it
	// recorded that turn as interrupted. An interrupted run is reconciled only
	// from a turn that was aborted after the run began.
	TurnStarted time.Time
	Aborted     bool
	// Usage is the thread's running token total as Codex last recorded it
	// during the latest top-level turn (the shape of a turn.completed usage);
	// nil when the turn recorded none. Tokens of a request still in flight are
	// not in it, so it is a lower bound for a turn that did not finish.
	Usage json.RawMessage
	// Requests are the model responses of the latest top-level turn, in order,
	// each with the usage Codex recorded for it (token_usage_record). Empty when
	// the record holds none, as older Codex versions write none.
	Requests []RolloutRequest
	// RequestsComplete says that Requests account for the whole turn: every
	// record advanced the turn's total by exactly its own usage, and no nested
	// turn recorded a request of its own.
	RequestsComplete bool
}

// RolloutRequest is one model response as Codex recorded it. Input includes
// the cached and cache-write tokens and Output the reasoning tokens, as Codex
// reports them; the request ledger normalizes them.
type RolloutRequest struct {
	ResponseID string
	Model      string
	Usage      rolloutCounters
	// ToolCalls are the native tool calls the response asked for: the calls
	// Codex recorded after the previous response and before this one's usage.
	ToolCalls int
	// Reconciled says the turn's recorded total advanced by exactly this
	// request's usage.
	Reconciled bool
}

// rolloutCounters are the token counters of a Codex usage object.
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

// FindCodexRollout returns the rollout file of a thread under the first home
// that holds it. The thread ID comes from the native stream and is validated
// before it is used in a path pattern.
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

// CodexHomes lists the directories that can hold Codex's sessions for a turn
// the app launched: an explicit CODEX_HOME, then the default ~/.codex.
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

// ScanCodexRollout reads the rollout of a thread and returns every command its
// code-mode calls ran. It reads a bounded amount and never fails the turn: the
// returned scan says what could and could not be established.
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
		Type   string          `json:"type"`
		Name   string          `json:"name"`
		CallID string          `json:"call_id"`
		Input  string          `json:"input"`
		Output json.RawMessage `json:"output"`
		// TurnID and RootTurnID identify a task_started record's turn; a nested
		// (child) turn has a root other than itself.
		TurnID     string `json:"turn_id"`
		RootTurnID string `json:"root_turn_id"`
		// Model and Effort are set on a turn_context record.
		Model  string `json:"model"`
		Effort string `json:"effort"`
		// Info carries the running token total of a token_count record.
		Info struct {
			TotalTokenUsage json.RawMessage `json:"total_token_usage"`
		} `json:"info"`
		// A token_usage_record carries one response's own usage and the turn's
		// running total after it.
		ResponseID     string           `json:"response_id"`
		Usage          *rolloutCounters `json:"usage"`
		TurnTokenUsage *rolloutCounters `json:"turn_token_usage"`
	} `json:"payload"`
}

// requestRecords collects the per-response usage records of one top-level
// turn and checks that they chain into the turn's running total.
type requestRecords struct {
	turnID   string
	requests []RolloutRequest
	total    rolloutCounters
	tools    int  // tool calls recorded since the previous response
	broken   bool // a record did not chain, was malformed or belongs to a nested turn
}

func (r *requestRecords) add(entry rolloutLine) {
	p := entry.Payload
	if p.TurnID != r.turnID {
		// A nested turn's requests are not in this turn's total; the records
		// then no longer account for the turn exactly.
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

// scanRollout parses rollout JSONL. Calls and results are matched by call ID,
// and only the latest top-level turn is read.
func scanRollout(r io.Reader) RolloutScan {
	scan := RolloutScan{Found: true}
	var model, effort string
	var usage json.RawMessage
	var started time.Time
	aborted := false
	calls := map[string]string{} // call ID to the script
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
				// A thread's record holds every turn, and a resumed turn appends to it.
				// Only the latest top-level turn belongs to the turn being reconciled.
				calls, order, results = map[string]string{}, nil, map[string]json.RawMessage{}
				records = requestRecords{turnID: entry.Payload.TurnID}
				model, effort, usage = "", "", nil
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
			// Any other native tool call (function_call, local_shell_call, ...)
			// is asked for by the response whose usage is recorded next.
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
	scan.TurnStarted, scan.Aborted, scan.Usage = started, aborted, usage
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

// readBoundedLine reads one line and drops it when it exceeds the bound, so a
// hostile or corrupt record cannot exhaust memory.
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

// codeModeText matches a call of the script's text() output function. Codex
// records one result part for every text() call, in call order, so a script
// that also prints something that is not a tool result still lines up.
var codeModeText = regexp.MustCompile(`\btext\(`)

// execCommandArgument matches the command of a tools.exec_command call whose
// cmd is a plain double-quoted string, the only form that is read statically.
var execCommandArgument = regexp.MustCompile(`^\{\s*cmd\s*:\s*("(?:[^"\\]|\\.)*")`)

type batchResult struct {
	ExitCode *int   `json:"exit_code"`
	Output   string `json:"output"`
}

// settledResult is a Promise.allSettled entry a script printed per command.
type settledResult struct {
	// Command is the command text a script printed beside the result, as
	// `text({command: cmds[i], result: r})` does when the commands come from a
	// list the script maps over.
	Command string `json:"command"`
	Result  struct {
		Status string      `json:"status"`
		Value  batchResult `json:"value"`
	} `json:"result"`
}

// batchSlot is one result part a script produces: a command, or something else.
type batchSlot struct {
	command   string // the literal command text, empty when not readable
	isCommand bool   // the part is an exec_command result
}

// commandIn reads the static command of the first exec_command call in script.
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

// slotsByText pairs each text() call with what it prints.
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

// slotsByTool pairs each tools.X( call with its result, for scripts that print
// each result through a loop or a helper instead of a literal text() call.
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

// resolveBatch pairs a script's outputs with the results Codex recorded. It
// returns a reason when the pairing cannot be established with certainty.
func resolveBatch(callID, script string, rawOutput json.RawMessage) ([]RolloutCommand, string) {
	var parts []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(rawOutput, &parts) != nil || len(parts) < 2 {
		return nil, "a code-mode call has no readable results"
	}
	// parts[0] is Codex's own "Script completed" banner; each output follows, in
	// order.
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
			// Codex recorded the command beside its result: that is the command,
			// whatever the script's shape.
			command, isKnown = printed, true
		case aligned && !slots[i].isCommand:
			continue // a different tool, such as a file read: not a command
		case aligned && slots[i].command != "":
			command, isKnown = slots[i].command, true
		case aligned:
			command = unresolvedCommand
		case !ok:
			continue // not a command result: another tool's output
		case i == 0:
			continue // the stream may already report it; never count it twice
		default:
			command = unresolvedCommand
		}
		if !ok {
			// A command whose result cannot be read keeps no invented exit status.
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

// allKnown reports whether every recovered command carries its own text, as
// when the script printed each command beside its result: nothing was matched
// by position, so nothing can have been mismatched.
func allKnown(commands []RolloutCommand) bool {
	for _, c := range commands {
		if !c.CommandKnown {
			return false
		}
	}
	return len(commands) > 0
}

// printedCommand returns the command a script printed beside a result.
func printedCommand(text string) string {
	var settled settledResult
	if json.Unmarshal([]byte(text), &settled) != nil || settled.Result.Status == "" {
		return ""
	}
	return settled.Command
}

// decodeResult reads a command result part: either the result object itself or
// the Promise.allSettled entry a script printed for it.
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

// squashCommand reduces a command to a quoting-independent form, so the
// stream's shell-wrapped rendering and the rollout's bare command compare
// equal. It is used only to avoid reporting one command twice.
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

// MissingCommands returns the rollout commands the stream did not report. A
// stream command consumes at most one rollout command, so a repeated command
// is still reported as often as it ran, and a true replay is not doubled.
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

// CommandTelemetryState summarizes a reconciled turn.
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

// maxReconciledOutput bounds the output one recovered command carries into the
// turn log; the observer keeps a shorter tail for evidence.
const maxReconciledOutput = 8 << 10

// commandReconciliation is the outcome of comparing a turn's streamed commands
// with its Codex session record.
type commandReconciliation struct {
	Model, Effort string
	// Usage is the turn's recorded token total, read only for an interrupted
	// turn the record can be tied to: the stream never reported it.
	Usage   *Usage
	Missing []RolloutCommand
	State   string
	// Reason explains PARTIAL and UNAVAILABLE.
	Reason string
	// Requests and RequestsComplete are the turn's per-response usage records
	// (see RolloutScan).
	Requests         []RolloutRequest
	RequestsComplete bool
}

// turnScope says which turn of a thread's record belongs to the run being
// reconciled. A run that completed is the thread's latest turn. An interrupted
// run is that turn only when Codex recorded it starting after the run began: a
// stop before Codex wrote the new turn leaves an earlier turn as the latest, and
// its commands must not be attributed to this run.
type turnScope struct {
	Interrupted bool
	Started     time.Time
}

// recordClockSkew absorbs the difference between the app's clock reading at
// launch and the timestamp Codex wrote for the turn it started.
const recordClockSkew = 2 * time.Second

// owns reports whether the scanned turn belongs to the run, and otherwise why
// it cannot be tied to it.
func (c turnScope) owns(scan RolloutScan) (string, bool) {
	if c.Interrupted && (c.Started.IsZero() || scan.TurnStarted.IsZero() || scan.TurnStarted.Before(c.Started.Add(-recordClockSkew))) {
		return "the Codex session record holds no turn started by this interrupted run", false
	}
	return "", true
}

// reconcileRollout reads the thread's record and returns the commands the
// stream missed, with their output bounded, and the turn's telemetry state.
func reconcileRollout(homes []string, threadID string, streamed []string, scope turnScope) commandReconciliation {
	scan := ScanCodexRollout(homes, threadID)
	if reason, ok := scope.owns(scan); scan.Found && !ok {
		// Nothing is attributed to a turn the record cannot be tied to.
		return commandReconciliation{State: CommandTelemetryUnavailable, Reason: reason}
	}
	if scope.Interrupted && scan.Found && !scan.Aborted {
		// The record shows the turn starting but not stopping, so a command may
		// have run after its last entry: the turn is not completely observed.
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

// InterruptedTurn is what the Codex session record adds to a turn the
// application lost before it could read the record itself.
type InterruptedTurn struct {
	// Missing are the commands the record holds and the application never saw.
	Missing []RolloutCommand
	// State is the turn's command telemetry (the CommandTelemetry* constants)
	// and Reason says why it is not complete.
	State, Reason string
	// Usage is the turn's token total from the record (PARTIAL), or nil when the
	// record holds none or cannot be tied to the turn.
	Usage *Usage
}

// ReconcileInterruptedTurn reads the thread's record for a turn that began at
// started and was cut off with the application, comparing it with the commands
// the application had streamed. Only a turn the record shows starting after
// started is attributed, exactly as for a turn the Director stopped.
func ReconcileInterruptedTurn(homes []string, threadID string, started time.Time, streamed []string) InterruptedTurn {
	r := reconcileRollout(homes, threadID, streamed, turnScope{Interrupted: true, Started: started})
	return InterruptedTurn{Missing: r.Missing, State: r.State, Reason: r.Reason, Usage: r.Usage}
}

// Observation is the command as an observed action: a command like any other
// for gates and evidence, and it keeps its source.
func (c RolloutCommand) Observation() Observation { return reconciledObservation(c) }

// interruptedUsage reads the usage Codex recorded for a turn that never
// reported its own. The total is the thread's running one, so core subtracts
// the earlier reports and the next turn subtracts this one; it is a lower bound
// of the turn (PARTIAL), never a complete measurement.
func interruptedUsage(scan RolloutScan) *Usage {
	if len(scan.Usage) == 0 {
		return nil
	}
	usage, err := codexUsage(scan.Usage)
	if err != nil {
		return nil
	}
	usage.Partial, usage.Model = true, scan.Model
	return &usage
}

// eventBody is the synthetic event carrying one recovered command.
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

// apply records the reconciliation on the turn result.
func (r commandReconciliation) apply(result *TurnResult) {
	result.CommandsReconciled = len(r.Missing)
	result.CommandTelemetry = r.State
	result.CommandTelemetryReason = r.Reason
}

// reconcileCommands adds the commands the stream missed, as synthetic events
// that travel the same path as native ones, and records the turn's command
// telemetry state. It runs once the process has exited, so the rollout is
// complete, and it never fails the turn.
func (s *codexStream) reconcileCommands(scope turnScope) {
	r := reconcileRollout(s.homes, s.result.NativeSessionID, s.streamed, scope)
	// The exec stream names no model or effort; Codex's own record does. Report
	// them as observed events so the turn's effective model is known, and
	// attribute the turn's usage to it.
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
		// The stopped turn never reached its terminal report; Codex's own record
		// holds the thread's running total at its last completed request.
		s.result.Usage = []Usage{*r.Usage}
	}
	if r.Model != "" {
		for i := range s.result.Usage {
			if s.result.Usage[i].Model == "" {
				s.result.Usage[i].Model = r.Model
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

// reportRequests reports each response the turn's record holds as a
// request.observed event, the per-request evidence the exec stream lacks. When
// the records account for the whole turn they also give the turn's peak
// request context; otherwise it stays unknown.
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
	// Input includes cached and cache-write tokens, so it is the whole prompt.
	s.result.Usage[0].PeakContext = &peak
}

func boundedText(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return "…" + strings.ToValidUTF8(text[len(text)-limit:], "")
}
