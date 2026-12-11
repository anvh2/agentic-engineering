// Package agent runs native Claude Code and Codex turns. The default adapter
// starts one process per turn. Opt-in persistent adapters retain a process and
// resume by native session ID after a crash.
//
// Adapters translate a TurnSpec into native CLI arguments and parse the
// native structured stream. They never restrict native tools; the only
// pre-approval they add is for the app's own MCP server.
package agent

import (
	"encoding/json"
	"os"
	"strings"
)

// Kind identifies a native CLI.
type Kind string

const (
	Claude Kind = "CLAUDE"
	Codex  Kind = "CODEX"
)

// ErrCollaborationUnavailable is the NativeError of a turn whose collaboration
// tool calls all failed.
const ErrCollaborationUnavailable = "every collaboration tool call failed"

// ErrBudgetReached is the NativeError of a turn that its harness stopped at the
// budget cap the runtime gave it.
const ErrBudgetReached = "the harness stopped at the budget cap of this turn"

// These NativeErrors are the runtime's own verdicts on a native stream that
// contradicts itself. They hold no provider text, so they can be kept with the
// turn and shown as they are.
const (
	errDuplicateResult     = "duplicate Claude terminal event" // a different result without work in between
	errClaudeStream        = "invalid Claude event stream"
	errClaudeIdentity      = "Claude session identity mismatch"
	errClaudeUsage         = "invalid Claude usage evidence"
	errCodexStream         = "invalid native event stream"
	errCodexIdentity       = "native session identity mismatch"
	errCodexUsage          = "invalid native usage"
	errCodexTerminalEvents = "conflicting terminal usage events"
)

// RuntimeVerdict reports whether a NativeError is one of the runtime's own
// fixed texts rather than provider text.
func RuntimeVerdict(nativeError string) bool {
	switch nativeError {
	case ErrCollaborationUnavailable, ErrBudgetReached, errDuplicateResult, errClaudeStream, errClaudeIdentity, errClaudeUsage,
		errCodexStream, errCodexIdentity, errCodexUsage, errCodexTerminalEvents:
		return true
	}
	return false
}

// ModelRejected reports whether provider error text says the account cannot use
// the requested model. It only selects a clearer message for the Director.
func ModelRejected(nativeError string) bool {
	text := strings.ToLower(nativeError)
	for _, marker := range []string{
		"model_not_in_accessible_catalog",
		"model_not_found",
		"issue with the selected model",
		"model is not supported",
	} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

// MaxNativeErrorBytes bounds provider error text kept with a turn.
const MaxNativeErrorBytes = 600

// MCPServerName is the name the app's MCP server is registered under in each
// launched session, added beside the user's own servers (never replacing
// them). It is long enough not to collide with a user-defined server. Tool
// names become mcp__agentic_engineering__<tool> in Claude.
const MCPServerName = "agentic_engineering"

// TokenEnv is the only channel for the per-turn bearer token. It never appears
// in argv, configuration files or persisted events.
const TokenEnv = "AE_TOKEN"

// Binary is a resolved executable. Path is a realpath, never a shim that
// needs an interpreter missing from the GUI PATH.
type Binary struct {
	Kind    Kind   `json:"kind"`
	Path    string `json:"path"`
	Version string `json:"version"`
}

// TurnSpec describes one native turn.
type TurnSpec struct {
	Binary  Binary
	Workdir string // the session's worktree
	// NativeSessionID resumes an existing native session when set. When empty a
	// new native session is created; Claude adapters may pre-assign it through
	// NewSessionID so the id is persisted before the process starts.
	NativeSessionID string
	NewSessionID    string
	Prompt          string
	// Instructions is the role bootstrap of a session being created. Codex keeps
	// it in the thread across resume (evidence E7); Claude keeps it only in the
	// process (see SessionInstructions).
	Instructions string
	// SessionInstructions is the bootstrap an existing session was created
	// with. Claude re-applies it when a new process resumes the session: Claude
	// Code 2.1.59 keeps --append-system-prompt in the process, not in the
	// session transcript, so without it a resume silently drops the bootstrap
	// and changes the cached prompt prefix (AEP-08 Attempt 2, turn 4).
	SessionInstructions string
	MCPURL              string
	Token               string `json:"-"`
	Model               string // optional native model selector
	Effort              string // optional requested reasoning effort; empty preserves native defaults
	// AddDirs are further directories of this participant's own workspace:
	// worktrees of the other linked repositories and its knowledge copy.
	AddDirs []string
	// Access selects the native permission mode for an unattended turn.
	Access         Access
	LeaseFiles     []*os.File
	Telemetry      *ClaudeTelemetry      `json:"-"`
	CodexTelemetry *CodexTelemetryTarget `json:"-"`
	CacheDirectory string                // owned per-session temporary Go cache, never a global setting
	// Traceparent is the W3C trace context of the AGENT span for this turn. It is
	// exported to the child as TRACEPARENT so tools it starts can correlate.
	Traceparent string
	// MaxBudgetUSD caps this one invocation where the harness supports it
	// (Claude's --max-budget-usd). Zero means no native cap. Codex has no such
	// flag, so a Codex turn is only ever bounded between turns.
	MaxBudgetUSD float64
	// Launch is the effective launch configuration (see ResolveLaunch): native
	// defaults, the owner's explicit overrides and the runtime optimization
	// profile. The zero value launches the harness exactly as configured.
	Launch LaunchConfig
	// SessionID is the runtime session this turn belongs to. A persistent
	// transport keys its long-lived process by it; a per-turn adapter ignores it.
	SessionID string
}

// Access is the native permission posture of one turn. Every value keeps the
// harness's own sandbox and permission system; none of them bypasses it.
type Access string

const (
	// AccessNative leaves the user's own permission configuration unchanged.
	AccessNative Access = ""
	// AccessImplement lets an unattended turn edit and run commands inside its
	// workspace sandbox.
	AccessImplement Access = "implement"
	// AccessReview lets an unattended turn run commands inside its workspace
	// sandbox without auto-accepting file edits.
	AccessReview Access = "review"
)

// Event is one native structured event, preserved raw with its source order.
type Event struct {
	Seq      int             `json:"seq"`
	Type     string          `json:"type"`
	NativeID string          `json:"native_id,omitempty"`
	Raw      json.RawMessage `json:"raw"`
	// Typed views of Raw, filled once by DecodeEvent and shared by every
	// consumer of the event, so no observer parses the same payload again.
	decoded bool
	claude  *claudeMessage
	system  *claudeSystem
	item    *codexItem
	request *requestObserved
	// reconciled is the command an ae.command.reconciled event carries.
	reconciled *RolloutCommand
}

// Usage is one provider-reported usage record, normalized without inventing
// values. Nil means not reported. UncachedInput excludes cache reads and
// writes for every provider (Codex input_tokens includes cached tokens and is
// converted; Claude input_tokens already excludes them).
type Usage struct {
	Provider             Kind            `json:"provider"`
	Model                string          `json:"model,omitempty"`
	UncachedInput        *int64          `json:"uncached_input"`
	CacheRead            *int64          `json:"cache_read"`
	CacheWrite           *int64          `json:"cache_write"`
	Output               *int64          `json:"output"`
	Reasoning            *int64          `json:"reasoning"`
	CostUSDEstimate      *float64        `json:"cost_usd_estimate"` // provider-reported API-equivalent estimate; never a bill
	NormalizationVersion int             `json:"normalization_version"`
	Raw                  json.RawMessage `json:"raw"`
	// SessionCumulative marks counters that total the whole native session, not
	// this turn. Codex always reports this way. Claude does when its stream
	// proves it: the invocation that created the session, and a resumed
	// invocation whose modelUsage exceeds the turn's own requests (CLI 2.1.329,
	// D-18). Core stores the difference from the session's previous report.
	SessionCumulative bool `json:"session_cumulative"`
	// SessionStart marks a report from the invocation that created the native
	// session, so a cumulative report has no earlier share to subtract.
	SessionStart bool `json:"session_start,omitempty"`
	// Turn holds this turn's own token counters when the stream proves them
	// while the report itself is session-cumulative. Core records these tokens
	// and derives only the cost from the cumulative report.
	Turn *TurnTokens `json:"turn,omitempty"`
	// PeakContext is the largest input context one model request of this turn
	// carried (uncached input + cache read + cache write); nil when the stream
	// does not show the turn's requests.
	PeakContext *int64 `json:"peak_context,omitempty"`
	// Partial marks counters that cover only part of the turn: the turn was
	// interrupted before its terminal report, or the report used more than the
	// turn's proven requests and the rest could not be attributed. The counters
	// are a lower bound, and the turn's usage coverage is incomplete.
	Partial bool `json:"partial,omitempty"`
}

// TurnTokens are token counters scoped to one turn.
type TurnTokens struct {
	UncachedInput int64 `json:"uncached_input"`
	CacheRead     int64 `json:"cache_read"`
	CacheWrite    int64 `json:"cache_write"`
	Output        int64 `json:"output"`
}

// NormalizationVersion is bumped whenever Usage mapping rules change.
const NormalizationVersion = 3

// TurnResult reports what the native stream said. Success is derived from
// structured events, never from the exit code alone: Codex exits 0 even when
// every MCP call was refused (evidence E5).
type TurnResult struct {
	NativeSessionID string  `json:"native_session_id"`
	FinalText       string  `json:"final_text"`
	Usage           []Usage `json:"usage"`
	// ToolFailures counts failed calls to the app's own MCP tools only (the
	// signal for a refused pre-approval, evidence E5). Failing native tools,
	// such as a red test run, are ordinary events and never fail a turn. A turn
	// in which every such call failed also carries a NativeError.
	ToolFailures int    `json:"tool_failures"`
	NativeError  string `json:"native_error,omitempty"`
	ExitCode     int    `json:"exit_code"`
	Interrupted  bool   `json:"interrupted"`
	// TelemetryDegraded names why optional observability was skipped or could
	// not be cleaned up for this turn. It never fails or changes the turn: a
	// turn that ran without telemetry is still a successful turn.
	TelemetryDegraded string `json:"telemetry_degraded,omitempty"`
	// Transport says how the turn reached the harness: TransportProcess (one
	// process per turn, resumed by session id), TransportPersistent (a process
	// that outlives its turn), or TransportFallback (persistent was asked for and
	// the turn ran per-turn instead; FallbackReason says why). Empty means a
	// per-turn adapter that has no persistent mode.
	Transport      string `json:"transport,omitempty"`
	FallbackReason string `json:"fallback_reason,omitempty"`
	// UsageUnverified marks usage read from a process that outlives its turn
	// whose scope this turn could not establish, so it must not be summed as if
	// it were per-turn. Claude establishes it per turn: the terminal counters
	// must equal the sum of the turn's own requests, or prove the turn's share
	// beside a session total (see turnProven).
	UsageUnverified bool `json:"usage_unverified,omitempty"`
	// ProcessReused reports, for TransportPersistent, that the turn ran in a
	// live process kept from an earlier turn. False means a process was started
	// for it (creating or resuming the native session). Session continuity and
	// process continuity are different facts; this records the second.
	ProcessReused bool `json:"process_reused,omitempty"`
	// CommandTelemetry states how completely the turn's commands were observed
	// (the CommandTelemetry* constants); empty when it was not assessed, which is
	// every non-Codex turn and any Codex turn that did not complete.
	// CommandTelemetryReason explains PARTIAL and UNAVAILABLE.
	CommandTelemetry       string `json:"command_telemetry,omitempty"`
	CommandTelemetryReason string `json:"command_telemetry_reason,omitempty"`
	// CommandsReconciled counts commands added from the Codex session record
	// that the native stream did not report.
	CommandsReconciled int `json:"commands_reconciled,omitempty"`
}

// Transports a turn may have used.
const (
	TransportProcess    = "PROCESS"
	TransportPersistent = "PERSISTENT"
	TransportFallback   = "FALLBACK"
)

// Reasons optional telemetry is skipped. They are stable identifiers, not
// error text, so no credential or path can leak through them.
const (
	TelemetryInvalidConfiguration = "invalid_configuration"
	TelemetryProfileUnavailable   = "profile_unavailable"
	TelemetryCleanupFailed        = "cleanup_failed"
)

// nativeError joins a stable prefix with bounded provider text.
func nativeError(prefix, detail string) string {
	detail = strings.TrimSpace(detail)
	if detail == "" {
		return prefix
	}
	if len(detail) > MaxNativeErrorBytes {
		detail = strings.ToValidUTF8(detail[:MaxNativeErrorBytes], "") + "…"
	}
	return prefix + ": " + detail
}

// TurnEnv keeps cache configuration local to this child process.
func TurnEnv(spec TurnSpec, extra map[string]string) []string {
	values := map[string]string{TokenEnv: spec.Token}
	for key, value := range extra {
		values[key] = value
	}
	if spec.CacheDirectory != "" {
		values["GOCACHE"] = spec.CacheDirectory
	}
	if parts := strings.Split(spec.Traceparent, "-"); len(parts) == 4 && len(parts[1]) == 32 && len(parts[2]) == 16 {
		values["TRACEPARENT"] = spec.Traceparent
		values["AE_TRACE_ID"] = parts[1]
	}
	return CleanEnv(values)
}

// Simulated reports whether the binary is the AgentMock stand-in. Its usage is
// simulated and never provider billing.
func (b Binary) Simulated() bool { return strings.HasPrefix(b.Path, "/mock/") }
