package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

type Kind string

const (
	Claude Kind = "CLAUDE"
	Codex  Kind = "CODEX"
)

func (k Kind) Label() string {
	if k == "" {
		return ""
	}
	return string(k[:1]) + strings.ToLower(string(k[1:]))
}

const ErrCollaborationUnavailable = "every collaboration tool call failed"

const ErrBudgetReached = "the harness stopped at the budget cap of this turn"

const (
	errDuplicateResult     = "duplicate Claude terminal event"
	errClaudeStream        = "invalid Claude event stream"
	errClaudeIdentity      = "Claude session identity mismatch"
	errClaudeUsage         = "invalid Claude usage evidence"
	errCodexStream         = "invalid native event stream"
	errCodexIdentity       = "native session identity mismatch"
	errCodexUsage          = "invalid native usage"
	errCodexTerminalEvents = "conflicting terminal usage events"
)

func RuntimeVerdict(nativeError string) bool {
	switch nativeError {
	case ErrCollaborationUnavailable, ErrBudgetReached, errDuplicateResult, errClaudeStream, errClaudeIdentity, errClaudeUsage,
		errCodexStream, errCodexIdentity, errCodexUsage, errCodexTerminalEvents:
		return true
	}
	return false
}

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

func ProviderLimited(nativeError string) bool {
	text := strings.ToLower(nativeError)
	for _, marker := range []string{
		"hit your usage limit",
		"usage limit reached",
		"usage limit exceeded",
		"hour limit reached",
		"weekly limit reached",
		"daily limit reached",
		"rate limit",
		"rate_limit",
		"insufficient_quota",
		"quota exceeded",
		"too many requests",
	} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	// Claude says "You've hit your 5-hour limit · resets 4:50am" (seen
	// 2026-12-26): the account's limit, whatever its period.
	if strings.Contains(text, "hit your") && strings.Contains(text, "limit") {
		return true
	}
	// A bare "limit reached" also names unrelated failures such as a full
	// context window, so it only counts when the message promises a reset.
	return strings.Contains(text, "limit reached") && strings.Contains(text, "reset")
}

// ProviderUnavailable reports whether a native error is an outage on the
// provider's side or on the way to it, which another run can get past. A limit
// is not an outage: ProviderLimited names those.
func ProviderUnavailable(nativeError string) bool {
	if ProviderLimited(nativeError) {
		return false
	}
	text := strings.ToLower(nativeError)
	for _, marker := range []string{
		"overloaded",
		"api error: 5",
		"api error: connection error",
		"api error: request timed out",
		"internal server error",
		"bad gateway",
		"service unavailable",
		"gateway timeout",
		"stream disconnected before completion",
		"error sending request",
		"econnreset",
		"etimedout",
		"enotfound",
	} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

const MaxNativeErrorBytes = 600

const MCPServerName = "agentic_engineering"

const TokenEnv = "AE_TOKEN"

type Binary struct {
	Kind    Kind   `json:"kind"`
	Path    string `json:"path"`
	Version string `json:"version"`
}

type TurnSpec struct {
	Binary              Binary
	Workdir             string
	NativeSessionID     string
	NewSessionID        string
	Prompt              string
	Instructions        string
	SessionInstructions string
	MCPURL              string
	Token               string `json:"-"`
	Model               string
	Effort              string
	AddDirs             []string
	Access              Access
	LeaseFiles          []*os.File
	Telemetry           *ClaudeTelemetry `json:"-"`
	// CacheDirectory is the one directory outside the worktrees the sandbox
	// lets the turn write; its go-build holds the shared Go build cache.
	CacheDirectory string
	// CLIDirectory holds the antra command. It is the last entry of PATH, so
	// it hides no tool. The turn gets no credential for the CLI: only its
	// commands that need none answer, such as antra repo and antra guide.
	CLIDirectory string
	// Worktrees are the issue's worktrees, which antra repo map covers.
	Worktrees []string
	// GoWork is a go.work joining the Go modules of the issue's worktrees;
	// the turn's Go commands use it through GOWORK.
	GoWork       string
	Traceparent  string
	MaxBudgetUSD float64
	Launch       LaunchConfig
	SessionID    string
}

type Access string

const (
	AccessNative    Access = ""
	AccessImplement Access = "implement"
	AccessReview    Access = "review"
)

type Event struct {
	Seq        int             `json:"seq"`
	Type       string          `json:"type"`
	NativeID   string          `json:"native_id,omitempty"`
	Raw        json.RawMessage `json:"raw"`
	decoded    bool
	claude     *claudeMessage
	system     *claudeSystem
	item       *codexItem
	request    *requestObserved
	final      *requestFinal
	reconciled *RolloutCommand
}

type Usage struct {
	Provider             Kind            `json:"provider"`
	Model                string          `json:"model,omitempty"`
	UncachedInput        *int64          `json:"uncached_input"`
	CacheRead            *int64          `json:"cache_read"`
	CacheWrite           *int64          `json:"cache_write"`
	Output               *int64          `json:"output"`
	Reasoning            *int64          `json:"reasoning"`
	CostUSDEstimate      *float64        `json:"cost_usd_estimate"`
	NormalizationVersion int             `json:"normalization_version"`
	Raw                  json.RawMessage `json:"raw"`
	SessionCumulative    bool            `json:"session_cumulative"`
	SessionStart         bool            `json:"session_start,omitempty"`
	Turn                 *TurnTokens     `json:"turn,omitempty"`
	PeakContext          *int64          `json:"peak_context,omitempty"`
	// ContextWindow is the model's context window as the harness reported
	// it (Claude result modelUsage contextWindow, Codex token_count
	// model_context_window); nil when not reported.
	ContextWindow *int64 `json:"context_window,omitempty"`
	Partial       bool   `json:"partial,omitempty"`
}

type TurnTokens struct {
	UncachedInput int64 `json:"uncached_input"`
	CacheRead     int64 `json:"cache_read"`
	CacheWrite    int64 `json:"cache_write"`
	Output        int64 `json:"output"`
}

const NormalizationVersion = 3

type TurnResult struct {
	NativeSessionID        string  `json:"native_session_id"`
	FinalText              string  `json:"final_text"`
	Usage                  []Usage `json:"usage"`
	ToolFailures           int     `json:"tool_failures"`
	NativeError            string  `json:"native_error,omitempty"`
	ExitCode               int     `json:"exit_code"`
	Interrupted            bool    `json:"interrupted"`
	TelemetryDegraded      string  `json:"telemetry_degraded,omitempty"`
	Transport              string  `json:"transport,omitempty"`
	CommandTelemetry       string  `json:"command_telemetry,omitempty"`
	CommandTelemetryReason string  `json:"command_telemetry_reason,omitempty"`
	CommandsReconciled     int     `json:"commands_reconciled,omitempty"`
	// SessionMissing is set when the harness no longer holds the session the
	// turn should have resumed, so nothing ran.
	SessionMissing bool `json:"session_missing,omitempty"`
	// Stderr is the end of the native process's error output when the turn
	// did not finish cleanly. It is unredacted and may hold anything the
	// harness printed, so it goes only to the turn's local evidence file.
	Stderr string `json:"-"`
}

const TransportProcess = "PROCESS"

const (
	TelemetryInvalidConfiguration = "invalid_configuration"
)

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

func TurnEnv(spec TurnSpec, extra map[string]string) []string {
	values := map[string]string{TokenEnv: spec.Token}
	for key, value := range extra {
		values[key] = value
	}
	// A harness installed by a Node version manager starts with
	// "#!/usr/bin/env node", and node sits only beside it. Discovery already
	// probes with this directory first, so the turn must find node there too.
	if filepath.IsAbs(spec.Binary.Path) && !spec.Binary.Simulated() {
		base := values["PATH"]
		if base == "" {
			base = ResolvedPATH()
		}
		values["PATH"] = filepath.Dir(spec.Binary.Path) + string(os.PathListSeparator) + base
	}
	if spec.CLIDirectory != "" {
		base := values["PATH"]
		if base == "" {
			base = ResolvedPATH()
		}
		values["PATH"] = base + string(os.PathListSeparator) + spec.CLIDirectory
	}
	if len(spec.Worktrees) > 0 {
		values[models.WorktreesEnv] = strings.Join(spec.Worktrees, string(os.PathListSeparator))
	}
	if spec.CacheDirectory != "" {
		values["GOCACHE"] = filepath.Join(spec.CacheDirectory, "go-build")
	}
	if spec.GoWork != "" {
		values["GOWORK"] = spec.GoWork
	}
	if parts := strings.Split(spec.Traceparent, "-"); len(parts) == 4 && len(parts[1]) == 32 && len(parts[2]) == 16 {
		values["TRACEPARENT"] = spec.Traceparent
		values["AE_TRACE_ID"] = parts[1]
	}
	return CleanEnv(values)
}

func (b Binary) Simulated() bool { return strings.HasPrefix(b.Path, "/mock/") }
