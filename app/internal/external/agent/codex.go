package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	team "github.com/anvh2/agentic-engineering/app/internal/models/team"
)

// CodexArgs preserves user instructions, tools, skills, apps, plugins and
// configuration under both profiles. Only this application's bounded MCP
// tools are preapproved; execution remains in the native workspace-write
// sandbox. The token itself is never an argument.
func CodexArgs(spec TurnSpec) ([]string, error) {
	if spec.Binary.Kind != Codex || !filepath.IsAbs(spec.Binary.Path) || !filepath.IsAbs(spec.Workdir) || spec.Token == "" || spec.Prompt == "" {
		return nil, errors.New("invalid Codex turn specification")
	}
	u, err := url.Parse(spec.MCPURL)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.Path != "/mcp" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return nil, errors.New("non-local Codex MCP endpoint")
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return nil, errors.New("invalid MCP port")
	}
	// Quote TOML string values, not shell text: argv is passed directly to exec.
	args := []string{"exec", "--json", "--sandbox", "workspace-write", "--cd", spec.Workdir,
		"-c", "mcp_servers." + MCPServerName + ".url=" + strconv.Quote(spec.MCPURL),
		"-c", "mcp_servers." + MCPServerName + ".bearer_token_env_var=" + strconv.Quote(TokenEnv),
		"-c", "mcp_servers." + MCPServerName + ".default_tools_approval_mode=\"approve\"",
	}
	if len(spec.Launch.ExcludedSkills) > 0 {
		return nil, ErrLaunchOverrideUnsupported // ResolveLaunch refuses it first; never launch without it
	}
	args = append(args, spec.Launch.Native().CodexConfig...)
	for _, dir := range spec.AddDirs {
		if !filepath.IsAbs(dir) {
			return nil, errors.New("additional directories must be absolute")
		}
		args = append(args, "--add-dir", dir)
	}
	if spec.Model != "" {
		args = append(args, "--model", spec.Model)
	}
	if spec.Effort != "" {
		if err := team.ValidateEffort(team.HarnessCodex, spec.Effort); err != nil {
			return nil, err
		}
		args = append(args, "-c", "model_reasoning_effort="+strconv.Quote(spec.Effort))
	}
	if spec.NativeSessionID != "" {
		// Never implicitly resume --last or accept a command-line switch as an ID.
		if strings.HasPrefix(spec.NativeSessionID, "-") || strings.ContainsAny(spec.NativeSessionID, "\x00\r\n") {
			return nil, errors.New("invalid native session ID")
		}
		args = append(args, "resume", spec.NativeSessionID)
	} else if spec.Instructions != "" {
		args = append(args, "-c", "developer_instructions="+strconv.Quote(spec.Instructions))
	}
	// Task text is consumed from stdin, not argv (which other processes can read).
	args = append(args, "-")
	return args, nil
}

type codexStream struct {
	result     TurnResult
	seq        int
	completed  bool
	completion []byte
	token      string
	emit       func(Event)
	succeeded  int    // successful calls to this app's MCP tools
	lastError  string // most recent non-fatal error event
	// streamed holds the command of every command_execution the stream
	// reported, and homes the Codex homes that may hold this thread's session
	// record. finish reconciles the two; no homes means the record is unavailable.
	streamed []string
	homes    []string
	// started is when the run began; an interrupted run is reconciled only
	// from a turn Codex recorded after it.
	started time.Time
}

func (s *codexStream) line(line []byte) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return
	}
	// Credentials must never enter raw events or diagnostics.
	line = redactLine(line, s.token)
	var ev struct {
		Type     string          `json:"type"`
		ThreadID string          `json:"thread_id"`
		Usage    json.RawMessage `json:"usage"`
		Error    json.RawMessage `json:"error"`
		Message  string          `json:"message"`
		Item     struct {
			Type    string          `json:"type"`
			Text    string          `json:"text"`
			Command string          `json:"command"`
			Server  string          `json:"server"`
			Status  string          `json:"status"`
			Error   json.RawMessage `json:"error"`
		} `json:"item"`
	}
	if err := json.Unmarshal(line, &ev); err != nil || ev.Type == "" {
		s.result.NativeError = "invalid native event stream"
		return
	}
	s.seq++
	if ev.Type == "thread.started" {
		if ev.ThreadID == "" || (s.result.NativeSessionID != "" && s.result.NativeSessionID != ev.ThreadID) {
			s.result.NativeError = "native session identity mismatch"
		} else {
			s.result.NativeSessionID = ev.ThreadID
		}
	}
	if s.emit != nil {
		s.emit(Event{
			Seq:      s.seq,
			Type:     ev.Type,
			NativeID: s.result.NativeSessionID,
			Raw:      append(json.RawMessage(nil), line...),
		})
	}
	switch ev.Type {
	case "item.completed":
		if ev.Item.Type == "agent_message" {
			s.result.FinalText = ev.Item.Text
		}
		if ev.Item.Type == "command_execution" && ev.Item.Status != "declined" {
			s.streamed = append(s.streamed, ev.Item.Command)
		}
		if ev.Item.Type != "mcp_tool_call" || ev.Item.Server != MCPServerName {
			return // A red test run or a denied native command is ordinary work.
		}
		if ev.Item.Status == "failed" || (len(ev.Item.Error) > 0 && string(ev.Item.Error) != "null") {
			s.result.ToolFailures++
		} else {
			s.succeeded++
		}
	case "error":
		// Codex reports retries and other recoverable conditions this way.
		s.lastError = ev.Message
	case "turn.failed":
		var failure struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal(ev.Error, &failure); err != nil || failure.Message == "" {
			failure.Message = s.lastError
		}
		s.result.NativeError = nativeError("Codex turn failed", failure.Message)
	case "turn.completed":
		if s.completed {
			if !bytes.Equal(s.completion, ev.Usage) {
				s.result.NativeError = "conflicting terminal usage events"
			}
			return
		}
		s.completed = true
		s.completion = append([]byte(nil), ev.Usage...)
		if len(ev.Usage) > 0 && string(ev.Usage) != "null" {
			usage, err := codexUsage(ev.Usage)
			if err != nil {
				s.result.NativeError = "invalid native usage"
				return
			}
			s.result.Usage = []Usage{usage}
		}
	}
}
func codexUsage(raw json.RawMessage) (Usage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return Usage{}, errors.New("invalid usage object")
	}
	get := func(key string) (*int64, error) {
		v, ok := m[key]
		if !ok || string(v) == "null" {
			return nil, nil
		}
		var n int64
		if err := json.Unmarshal(v, &n); err != nil || n < 0 {
			return nil, fmt.Errorf("invalid %s", key)
		}
		return &n, nil
	}
	// turn.completed reports the thread's running total, including earlier turns.
	u := Usage{
		Provider:             Codex,
		NormalizationVersion: NormalizationVersion,
		SessionCumulative:    true,
		Raw:                  append(json.RawMessage(nil), raw...),
	}
	input, err := get("input_tokens")
	if err != nil {
		return u, err
	}
	for _, field := range []struct {
		key  string
		dest **int64
	}{{"cached_input_tokens", &u.CacheRead}, {"cache_write_input_tokens", &u.CacheWrite}, {"output_tokens", &u.Output}, {"reasoning_output_tokens", &u.Reasoning}} {
		*field.dest, err = get(field.key)
		if err != nil {
			return u, err
		}
	}
	if input != nil && u.CacheRead != nil && (u.CacheWrite == nil || *u.CacheWrite == 0) {
		if *u.CacheRead > *input {
			return u, errors.New("cached input exceeds total input")
		}
		n := *input - *u.CacheRead
		u.UncachedInput = &n
	}
	// No model or billed cost is invented from the caller's optional model alias.
	return u, nil
}
func (s *codexStream) finish(exit int, interrupted bool, runErr error) (TurnResult, error) {
	s.result.ExitCode = exit
	s.result.Interrupted = interrupted
	if s.result.NativeError == "" && s.result.ToolFailures > 0 && s.succeeded == 0 {
		s.result.NativeError = ErrCollaborationUnavailable
	}
	if s.result.NativeError == "" && !s.completed && s.lastError != "" {
		s.result.NativeError = nativeError("Codex turn failed", s.lastError)
	}
	if runErr != nil {
		return s.result, errors.New("native process failed")
	}
	if interrupted {
		// The commands run before the stop are in Codex's own record, and a
		// failed one must reach evidence. Whatever was in flight is not.
		s.reconcileCommands(turnScope{Interrupted: true, Started: s.started})
		return s.result, errors.New("native turn interrupted")
	}
	if exit != 0 {
		return s.result, errors.New("native process exited unsuccessfully")
	}
	if !s.completed || s.result.NativeSessionID == "" {
		return s.result, errors.New("native completion evidence missing")
	}
	s.reconcileCommands(turnScope{})
	if s.result.NativeError != "" {
		return s.result, errors.New("native turn reported failures")
	}
	return s.result, nil
}
