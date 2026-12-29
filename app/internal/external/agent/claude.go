package agent

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/harness"
)

type ClaudeAdapter struct{}

func claudeSandboxSettings(cacheDirectory string) (*claudeSandboxSettingsValue, error) {
	sandbox := &claudeSandboxSettingsValue{
		Enabled:                  true,
		AutoAllowBashIfSandboxed: true,
		AllowUnsandboxedCommands: false,
	}
	if cacheDirectory != "" {
		if !filepath.IsAbs(cacheDirectory) || filepath.Clean(cacheDirectory) != cacheDirectory || filepath.Dir(cacheDirectory) == cacheDirectory {
			return nil, errors.New("the build cache directory must be a clean absolute path below the root")
		}
		sandbox.Filesystem = &claudeSandboxFilesystem{AllowWrite: []string{cacheDirectory}}
	}
	return sandbox, nil
}

type claudeSandboxFilesystem struct {
	AllowWrite []string `json:"allowWrite"`
}

func (ClaudeAdapter) Kind() Kind { return Claude }

func ClaudeArgs(spec TurnSpec, mcpConfigPath string) ([]string, error) {
	if spec.Binary.Kind != Claude || !filepath.IsAbs(spec.Binary.Path) ||
		!filepath.IsAbs(spec.Workdir) || spec.Prompt == "" || spec.Token == "" ||
		!filepath.IsAbs(mcpConfigPath) {
		return nil, errors.New("invalid Claude turn specification")
	}
	if err := validateMCPURL(spec.MCPURL); err != nil {
		return nil, err
	}
	args := []string{"-p", "--output-format", "stream-json", "--verbose", "--mcp-config", mcpConfigPath, "--allowedTools"}
	for _, tool := range CollaborationTools {
		args = append(args, "mcp__"+MCPServerName+"__"+tool)
	}
	native := spec.Launch.Native()
	settings := claudeSettings{ClaudeSettings: native.ClaudeSettings()}
	if spec.Access == AccessImplement || spec.Access == AccessReview {
		sandbox, err := claudeSandboxSettings(spec.CacheDirectory)
		if err != nil {
			return nil, err
		}
		settings.Sandbox = sandbox
	}
	if !settings.empty() {
		encoded, err := settings.encode()
		if err != nil {
			return nil, err
		}
		args = append(args, "--settings", encoded)
	}
	if len(native.DisallowedTools) > 0 {
		args = append(args, "--disallowedTools", strings.Join(native.DisallowedTools, ","))
	}
	if spec.Access == AccessImplement {
		args = append(args, "--permission-mode", "acceptEdits")
	}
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
		if err := harness.ValidateEffort(models.HarnessClaude, spec.Effort); err != nil {
			return nil, err
		}
		args = append(args, "--effort", spec.Effort)
	}
	if spec.MaxBudgetUSD > 0 {
		args = append(args, "--max-budget-usd", strconv.FormatFloat(math.Ceil(spec.MaxBudgetUSD*100)/100, 'f', 2, 64))
	}
	if spec.NativeSessionID != "" {
		if strings.HasPrefix(spec.NativeSessionID, "-") || strings.ContainsAny(spec.NativeSessionID, "\x00\r\n") {
			return nil, errors.New("invalid Claude session id")
		}
		args = append(args, "--resume", spec.NativeSessionID)
		if bootstrap := cmp.Or(spec.SessionInstructions, spec.Instructions); bootstrap != "" {
			args = append(args, "--append-system-prompt", bootstrap)
		}
	} else {
		if spec.NewSessionID == "" || strings.HasPrefix(spec.NewSessionID, "-") ||
			strings.ContainsAny(spec.NewSessionID, "\x00\r\n") {
			return nil, errors.New("new Claude session id required")
		}
		args = append(args, "--session-id", spec.NewSessionID)
		if spec.Instructions != "" {
			args = append(args, "--append-system-prompt", spec.Instructions)
		}
	}
	return args, nil
}

func validateMCPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" ||
		u.Port() == "" || u.Path != "/mcp" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return errors.New("MCP endpoint must be local")
	}
	return nil
}

func writeClaudeMCPConfig(directory, endpoint string, alwaysLoad bool) (string, error) {
	if err := validateMCPURL(endpoint); err != nil {
		return "", err
	}
	server := map[string]any{
		"type": "http", "url": endpoint,
		"headers": map[string]string{"Authorization": "Bearer ${AE_TOKEN}"},
	}
	if alwaysLoad {
		server["alwaysLoad"] = true
	}
	config := map[string]any{"mcpServers": map[string]any{MCPServerName: server}}
	data, err := json.Marshal(config)
	if err != nil {
		return "", err
	}
	path := filepath.Join(directory, "mcp.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		return "", err
	}
	return path, nil
}

func (ClaudeAdapter) Run(ctx context.Context, spec TurnSpec, emit func(Event)) (turnResult TurnResult, runErr error) {
	directory, err := os.MkdirTemp("", "ae-claude-mcp-*")
	if err != nil {
		return TurnResult{}, fmt.Errorf("create MCP config directory: %w", err)
	}
	defer func() {
		if cleanupErr := os.RemoveAll(directory); cleanupErr != nil {
			runErr = errors.Join(runErr, fmt.Errorf("remove Claude MCP config directory: %w", cleanupErr))
		}
	}()
	path, err := writeClaudeMCPConfig(directory, spec.MCPURL, spec.Launch.Native().AlwaysLoadCollaborationTools)
	if err != nil {
		return TurnResult{}, err
	}
	args, err := ClaudeArgs(spec, path)
	if err != nil {
		return TurnResult{}, err
	}
	env := map[string]string{TokenEnv: spec.Token}
	telemetryDegraded := ""
	if spec.Telemetry != nil {
		if extra, err := spec.Telemetry.Environment(); err != nil {
			telemetryDegraded = TelemetryInvalidConfiguration
		} else {
			for key, value := range extra {
				env[key] = value
			}
		}
	}
	defer func() { turnResult.TelemetryDegraded = telemetryDegraded }()
	stream := &claudeStream{
		token:      spec.Token,
		emit:       emit,
		resumed:    spec.NativeSessionID != "",
		fresh:      true,
		transcript: newClaudeTranscript(ClaudeHomes()),
	}
	process := ProcessSpec{
		LeaseFiles: spec.LeaseFiles,
		Path:       spec.Binary.Path,
		Args:       args,
		Dir:        spec.Workdir,
		Env:        TurnEnv(spec, env),
		Stdin:      []byte(spec.Prompt),
		OnLine:     stream.line,
		Finished:   func() bool { return stream.completed },
	}
	result, err := RunProcess(ctx, process)
	stream.reportFinalOutputs(stream.completed)
	if err != nil && ctx.Err() != nil {
		stream.result.Interrupted = true
		stream.keepObservedRequests()
		return stream.result, nil
	}
	if err != nil {
		stream.keepObservedRequests()
		return stream.result, fmt.Errorf("run claude: %w", err)
	}
	stream.result.ExitCode = result.ExitCode
	stream.result.Interrupted = result.Interrupted
	if result.Interrupted || result.ExitCode != 0 || !stream.completed {
		stream.keepObservedRequests()
	}
	if result.ExitCode != 0 || !stream.completed || stream.result.NativeError != "" {
		stream.result.Stderr = result.StderrTail
	}
	stream.checkCollaboration()
	if result.Interrupted || result.ExitCode != 0 || stream.result.NativeError != "" {
		return stream.result, nil
	}
	if !stream.completed || stream.result.NativeSessionID == "" {
		return stream.result, errors.New("missing Claude completion evidence")
	}
	return stream.result, nil
}

type claudeStream struct {
	result           TurnResult
	token            string
	emit             func(Event)
	seq              int
	completed        bool
	results          []claudeEvent
	lines            [][]byte
	reopened, worked bool
	reported         []Usage
	reportedOwn      bool
	unreported       map[string]bool
	resumed          bool
	fresh            bool
	version          string
	invocation       bool
	collaboration    map[string]bool
	succeeded        int
	requests         map[string]inputCounters
	models           map[string]string
	resultInput      *inputCounters
	modelInputs      []inputCounters
	transcript       *claudeTranscript
	unsettled        []string
}

type inputCounters struct {
	Input      int64 `json:"input_tokens"`
	CacheRead  int64 `json:"cache_read_input_tokens"`
	CacheWrite int64 `json:"cache_creation_input_tokens"`
}

func (c *inputCounters) add(o inputCounters) {
	c.Input += o.Input
	c.CacheRead += o.CacheRead
	c.CacheWrite += o.CacheWrite
}

func (c inputCounters) total() int64 { return c.Input + c.CacheRead + c.CacheWrite }

type claudeAssistant struct {
	ParentToolUseID *string `json:"parent_tool_use_id"`
	Message         struct {
		ID    string         `json:"id"`
		Model string         `json:"model"`
		Usage *inputCounters `json:"usage"`
	} `json:"message"`
}

func mainThreadRequest(line []byte) *claudeAssistant {
	var event claudeAssistant
	if json.Unmarshal(line, &event) != nil || event.ParentToolUseID != nil || event.Message.ID == "" || event.Message.Usage == nil {
		return nil
	}
	return &event
}

func (s *claudeStream) trackRequest(event claudeAssistant) {
	if s.requests == nil {
		s.requests, s.models, s.unreported = map[string]inputCounters{}, map[string]string{}, map[string]bool{}
	}
	if _, known := s.requests[event.Message.ID]; !known {
		s.unreported[event.Message.ID] = true
		s.worked, s.completed = true, false
		s.unsettled = append(s.unsettled, event.Message.ID)
	}
	s.requests[event.Message.ID] = *event.Message.Usage
	s.models[event.Message.ID] = event.Message.Model
}

func (s *claudeStream) reportFinalOutputs(includeLast bool) {
	if s.transcript == nil || len(s.unsettled) == 0 || s.result.NativeSessionID == "" {
		return
	}
	outputs := s.transcript.finalOutputs(s.result.NativeSessionID)
	pending := s.unsettled[:0]
	for i, id := range s.unsettled {
		output, ok := outputs[id]
		if !ok || !includeLast && i == len(s.unsettled)-1 {
			pending = append(pending, id)
			continue
		}
		delete(outputs, id)
		raw, err := json.Marshal(map[string]any{"type": EventRequestFinal, "id": id, "output": output, "source": "claude-transcript"})
		if err != nil || s.emit == nil {
			continue
		}
		s.seq++
		s.emit(Event{Seq: s.seq, Type: EventRequestFinal, NativeID: s.result.NativeSessionID, Raw: raw})
	}
	s.unsettled = pending
}

func (s *claudeStream) keepObservedRequests() {
	if s.completed || len(s.requests) == 0 || len(s.results) == 0 && len(s.result.Usage) > 0 {
		return
	}
	byModel := map[string]*inputCounters{}
	var peak int64
	for id, r := range s.requests {
		peak = max(peak, r.total())
		if s.reportedOwn && !s.unreported[id] {
			continue
		}
		sum := byModel[s.models[id]]
		if sum == nil {
			sum = &inputCounters{}
			byModel[s.models[id]] = sum
		}
		sum.add(r)
	}
	var kept []Usage
	if s.reportedOwn {
		for _, u := range s.reported {
			u.Partial, u.SessionCumulative, u.SessionStart = true, false, false
			if sum := byModel[u.Model]; sum != nil {
				sum.add(inputCounters{
					Input:      value(u.UncachedInput),
					CacheRead:  value(u.CacheRead),
					CacheWrite: value(u.CacheWrite),
				})
				u.UncachedInput, u.CacheRead, u.CacheWrite, u.PeakContext = &sum.Input, &sum.CacheRead, &sum.CacheWrite, &peak
				delete(byModel, u.Model)
			}
			kept = append(kept, u)
		}
	}
	for _, model := range slices.Sorted(maps.Keys(byModel)) {
		sum, top := byModel[model], peak
		u := Usage{
			Provider:             Claude,
			Model:                model,
			NormalizationVersion: NormalizationVersion,
			UncachedInput:        &sum.Input,
			CacheRead:            &sum.CacheRead,
			CacheWrite:           &sum.CacheWrite,
			PeakContext:          &top,
			Partial:              true,
			Raw:                  json.RawMessage(`null`),
		}
		for _, r := range s.reported {
			if r.Model == model && r.Turn != nil {
				output := r.Turn.Output
				u.Output = &output
			}
		}
		kept = append(kept, u)
	}
	s.result.Usage = kept
}

func (s *claudeStream) mainThreadModel() string {
	model := ""
	for id := range s.requests {
		switch m := s.models[id]; {
		case m == "<synthetic>":
		case m == "" || (model != "" && m != model):
			return ""
		default:
			model = m
		}
	}
	return model
}

func (s *claudeStream) turnScoped() bool {
	if s.resultInput == nil || len(s.requests) == 0 {
		return false
	}
	var sum inputCounters
	for _, r := range s.requests {
		sum.Input += r.Input
		sum.CacheRead += r.CacheRead
		sum.CacheWrite += r.CacheWrite
	}
	if sum != *s.resultInput {
		return false
	}
	return slices.Contains(s.modelInputs, sum)
}

type claudeEvent struct {
	Type       string                     `json:"type"`
	SessionID  string                     `json:"session_id"`
	Subtype    string                     `json:"subtype"`
	Version    string                     `json:"claude_code_version"`
	IsError    bool                       `json:"is_error"`
	Result     string                     `json:"result"`
	Errors     []string                   `json:"errors"`
	Usage      json.RawMessage            `json:"usage"`
	ModelUsage map[string]json.RawMessage `json:"modelUsage"`
	TotalCost  *float64                   `json:"total_cost_usd"`
}

func (s *claudeStream) line(line []byte) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return
	}
	line = redactLine(line, s.token)
	var event claudeEvent
	if err := json.Unmarshal(line, &event); err != nil || event.Type == "" {
		s.result.NativeError = errClaudeStream
		return
	}
	if event.SessionID != "" {
		if s.result.NativeSessionID != "" && s.result.NativeSessionID != event.SessionID {
			s.result.NativeError = errClaudeIdentity
		} else {
			s.result.NativeSessionID = event.SessionID
		}
	}
	var request *claudeAssistant
	if event.Type == "assistant" {
		if request = mainThreadRequest(line); request != nil {
			if _, known := s.requests[request.Message.ID]; !known {
				s.reportFinalOutputs(true)
			}
		}
	}
	s.seq++
	if s.emit != nil {
		s.emit(Event{
			Seq:      s.seq,
			Type:     event.Type,
			NativeID: s.result.NativeSessionID,
			Raw:      append(json.RawMessage(nil), line...),
		})
	}
	if event.Type == "system" && event.Subtype == "init" {
		s.version = cmp.Or(s.version, event.Version)
		if len(s.results) > 0 {
			s.reopened, s.completed = true, false
		}
	}
	if event.Type == "assistant" || event.Type == "user" {
		s.trackCollaboration(line)
	}
	if request != nil {
		s.trackRequest(*request)
	}
	if event.Type != "result" {
		return
	}
	s.finishResult(line, event)
}

func (s *claudeStream) finishResult(line []byte, event claudeEvent) {
	if slices.ContainsFunc(s.lines, func(known []byte) bool { return bytes.Equal(known, line) }) {
		s.completed = !s.worked
		return
	}
	if len(s.results) > 0 && !s.reopened && !s.worked {
		s.result.NativeError = errDuplicateResult
		return
	}
	s.completed, s.reopened, s.worked = true, false, false
	s.results, s.lines = append(s.results, event), append(s.lines, bytes.Clone(line))
	s.result.FinalText = cmp.Or(event.Result, s.result.FinalText)
	switch {
	case event.Subtype == "error_max_budget_usd":
		s.result.NativeError = ErrBudgetReached
	case event.IsError || event.Subtype != "success":
		// A run that ends before the model answers has no result text; the
		// reason is then in its errors.
		s.result.NativeError = nativeError("Claude turn failed", cmp.Or(event.Result, strings.Join(event.Errors, "; ")))
	}

	whole := s.mergedReport()
	s.resultInput, s.modelInputs, s.invocation = nil, nil, false
	if len(whole.Usage) > 0 && string(whole.Usage) != "null" {
		var counters inputCounters
		if json.Unmarshal(whole.Usage, &counters) == nil {
			s.resultInput = &counters
		}
	}
	for _, raw := range whole.ModelUsage {
		if m, ok := modelInput(raw); ok {
			s.modelInputs = append(s.modelInputs, m)
		}
	}
	usage, err := claudeUsage(whole, s.resumed)
	if err != nil {
		s.result.NativeError = errClaudeUsage
		return
	}
	s.result.Usage = s.scope(usage, whole)
	s.reported, s.reportedOwn = s.result.Usage, s.turnScoped() || s.invocation
	clear(s.unreported)
}

func modelInput(raw json.RawMessage) (inputCounters, bool) {
	var m struct {
		Input      int64 `json:"inputTokens"`
		CacheRead  int64 `json:"cacheReadInputTokens"`
		CacheWrite int64 `json:"cacheCreationInputTokens"`
	}
	err := json.Unmarshal(raw, &m)
	return inputCounters{Input: m.Input, CacheRead: m.CacheRead, CacheWrite: m.CacheWrite}, err == nil
}

func (s *claudeStream) mergedReport() claudeEvent {
	last := s.results[len(s.results)-1]
	if len(s.results) == 1 {
		return last
	}
	type totals struct {
		inputCounters
		Output int64 `json:"output_tokens"`
	}
	var (
		usage     totals
		complete  = true
		running   = true
		added     = map[string]claudeCounters{}
		cost      float64
		costKnown = true
	)
	for i, result := range s.results {
		var one totals
		if len(result.Usage) == 0 || string(result.Usage) == "null" || json.Unmarshal(result.Usage, &one) != nil {
			complete = false
		}
		usage.add(one.inputCounters)
		usage.Output += one.Output
		if result.TotalCost == nil {
			costKnown = false
		} else {
			cost += *result.TotalCost
		}
		for model, raw := range result.ModelUsage {
			var c claudeCounters
			if json.Unmarshal(raw, &c) != nil {
				return last
			}
			added[model] = added[model].plus(c)
		}
		if i > 0 {
			running = running && runningTotals(s.results[i-1], result)
		}
	}
	whole := last
	whole.Usage = nil
	if complete {
		whole.Usage, _ = json.Marshal(usage)
	}
	if running && !s.onlySumMatches(last.ModelUsage, added) {
		return whole
	}
	whole.ModelUsage, whole.TotalCost = map[string]json.RawMessage{}, nil
	for model, c := range added {
		whole.ModelUsage[model], _ = json.Marshal(c)
	}
	if costKnown {
		whole.TotalCost = &cost
	}
	return whole
}

func runningTotals(earlier, later claudeEvent) bool {
	if earlier.TotalCost != nil && later.TotalCost != nil && *later.TotalCost < *earlier.TotalCost {
		return false
	}
	for model, raw := range earlier.ModelUsage {
		before, ok := modelInput(raw)
		after, found := modelInput(later.ModelUsage[model])
		if !ok || !found || after.Input < before.Input || after.CacheRead < before.CacheRead || after.CacheWrite < before.CacheWrite {
			return false
		}
	}
	return true
}

func (s *claudeStream) onlySumMatches(last map[string]json.RawMessage, added map[string]claudeCounters) bool {
	var own inputCounters
	for _, r := range s.requests {
		own.add(r)
	}
	for _, raw := range last {
		if m, ok := modelInput(raw); ok && m == own {
			return false
		}
	}
	for _, c := range added {
		if (inputCounters{Input: value(c.Input), CacheRead: value(c.CacheRead), CacheWrite: value(c.CacheWrite)}) == own {
			return true
		}
	}
	return false
}

var claudeInvocationTotals = map[string]bool{"2.1.59": true}

func (s *claudeStream) scope(usage []Usage, event claudeEvent) []Usage {
	if len(s.requests) == 0 {
		return usage
	}
	var sum inputCounters
	var peak int64
	for _, r := range s.requests {
		sum.Input += r.Input
		sum.CacheRead += r.CacheRead
		sum.CacheWrite += r.CacheWrite
		peak = max(peak, r.Input+r.CacheRead+r.CacheWrite)
	}
	main := -1
	if model := s.mainThreadModel(); model != "" {
		main = slices.IndexFunc(usage, func(u Usage) bool { return u.Model == model })
	}
	if main < 0 {
		for i, u := range usage {
			if main < 0 || value(u.CacheRead)+value(u.UncachedInput) > value(usage[main].CacheRead)+value(usage[main].UncachedInput) {
				main = i
			}
		}
	}
	if main < 0 {
		return usage
	}
	usage[main].PeakContext = &peak
	if s.resultInput == nil || *s.resultInput != sum {
		return usage
	}
	reported := inputCounters{
		Input:      value(usage[main].UncachedInput),
		CacheRead:  value(usage[main].CacheRead),
		CacheWrite: value(usage[main].CacheWrite),
	}
	switch {
	case reported == sum:
		if !s.resumed {
			for i := range usage {
				usage[i].SessionCumulative, usage[i].SessionStart = true, true
			}
		}
	case reported.Input >= sum.Input && reported.CacheRead >= sum.CacheRead && reported.CacheWrite >= sum.CacheWrite:
		if s.fresh && claudeInvocationTotals[s.version] {
			s.invocation = true
			return usage
		}
		var output int64
		var counters struct {
			Output int64 `json:"output_tokens"`
		}
		if json.Unmarshal(event.Usage, &counters) == nil {
			output = counters.Output
		}
		for i := range usage {
			usage[i].SessionCumulative = true
		}
		usage[main].Turn = &TurnTokens{
			UncachedInput: sum.Input,
			CacheRead:     sum.CacheRead,
			CacheWrite:    sum.CacheWrite,
			Output:        output,
		}
	}
	return usage
}

func value(n *int64) int64 {
	if n == nil {
		return 0
	}
	return *n
}

func (s *claudeStream) trackCollaboration(line []byte) {
	var event struct {
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal(line, &event); err != nil {
		return
	}
	var blocks []claudeBlock
	if err := json.Unmarshal(event.Message.Content, &blocks); err != nil {
		return
	}
	for _, block := range blocks {
		if block.Type == "tool_use" && strings.HasPrefix(block.Name, "mcp__"+MCPServerName+"__") {
			if s.collaboration == nil {
				s.collaboration = map[string]bool{}
			}
			s.collaboration[block.ID] = true
		}
		if block.Type != "tool_result" || !s.collaboration[block.ToolUseID] {
			continue
		}
		delete(s.collaboration, block.ToolUseID)
		if block.IsError {
			s.result.ToolFailures++
		} else {
			s.succeeded++
		}
	}
}

func (s *claudeStream) checkCollaboration() {
	if s.result.NativeError == "" && s.result.ToolFailures > 0 && s.succeeded == 0 {
		s.result.NativeError = ErrCollaborationUnavailable
	}
}

type claudeCounters struct {
	Input      *int64   `json:"inputTokens"`
	CacheRead  *int64   `json:"cacheReadInputTokens"`
	CacheWrite *int64   `json:"cacheCreationInputTokens"`
	Output     *int64   `json:"outputTokens"`
	Reasoning  *int64   `json:"thinkingTokens"`
	Cost       *float64 `json:"costUSD"`
	// Window is the model's context window; it is a size, not a count, so
	// adding results keeps the latest reported one.
	Window *int64 `json:"contextWindow,omitempty"`
}

func (c claudeCounters) plus(o claudeCounters) claudeCounters {
	c.Input, c.CacheRead, c.CacheWrite = addCounts(c.Input, o.Input), addCounts(c.CacheRead, o.CacheRead), addCounts(c.CacheWrite, o.CacheWrite)
	c.Output, c.Reasoning, c.Cost = addCounts(c.Output, o.Output), addCounts(c.Reasoning, o.Reasoning), addCounts(c.Cost, o.Cost)
	if o.Window != nil {
		c.Window = o.Window
	}
	return c
}

func addCounts[N int64 | float64](a, b *N) *N {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	n := *a + *b
	return &n
}

func claudeUsage(event claudeEvent, resumed bool) ([]Usage, error) {
	if len(event.ModelUsage) > 0 {
		models := make([]string, 0, len(event.ModelUsage))
		for model := range event.ModelUsage {
			models = append(models, model)
		}
		sort.Strings(models)
		out := make([]Usage, 0, len(models))
		for _, model := range models {
			var c claudeCounters
			if err := json.Unmarshal(event.ModelUsage[model], &c); err != nil {
				return nil, err
			}
			if negative(c.Input, c.CacheRead, c.CacheWrite, c.Output, c.Reasoning) || (c.Cost != nil && *c.Cost < 0) {
				return nil, errors.New("negative usage")
			}
			reported := Usage{
				Provider:             Claude,
				Model:                model,
				NormalizationVersion: NormalizationVersion,
				UncachedInput:        c.Input,
				CacheRead:            c.CacheRead,
				CacheWrite:           c.CacheWrite,
				Output:               c.Output,
				Reasoning:            c.Reasoning,
				CostUSDEstimate:      c.Cost,
				ContextWindow:        positive(c.Window),
				SessionCumulative:    false,
				Raw:                  append(json.RawMessage(nil), event.ModelUsage[model]...),
			}
			out = append(out, reported)
		}
		return out, nil
	}
	if len(event.Usage) == 0 || string(event.Usage) == "null" {
		return nil, nil
	}
	var u struct {
		Input      *int64 `json:"input_tokens"`
		CacheRead  *int64 `json:"cache_read_input_tokens"`
		CacheWrite *int64 `json:"cache_creation_input_tokens"`
		Output     *int64 `json:"output_tokens"`
	}
	if err := json.Unmarshal(event.Usage, &u); err != nil {
		return nil, err
	}
	if negative(u.Input, u.CacheRead, u.CacheWrite, u.Output) {
		return nil, errors.New("negative usage")
	}
	cost := event.TotalCost
	_ = resumed
	return []Usage{{
		Provider:             Claude,
		NormalizationVersion: NormalizationVersion,
		UncachedInput:        u.Input,
		CacheRead:            u.CacheRead,
		CacheWrite:           u.CacheWrite,
		Output:               u.Output,
		CostUSDEstimate:      cost,
		Raw:                  append(json.RawMessage(nil), event.Usage...),
	}}, nil
}

// positive keeps a reported size only when it is above zero.
func positive(size *int64) *int64 {
	if size == nil || *size <= 0 {
		return nil
	}
	return size
}

func negative(counters ...*int64) bool {
	for _, c := range counters {
		if c != nil && *c < 0 {
			return true
		}
	}
	return false
}
