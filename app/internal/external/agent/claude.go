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

	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
)

// ClaudeAdapter executes headless Claude Code sessions. Native tools, skills,
// plugins, memory, connectors, hooks, deny rules and user MCP servers are
// preserved under every profile; only an owner's explicit skill exclusion
// (TurnSpec.Launch) turns one off. Our scoped MCP server
// is granted without an interactive prompt; file and shell access follow
// TurnSpec.Access, always inside Claude's own permission system.
type ClaudeAdapter struct{}

// claudeSandboxSettings returns the sandbox of implement and review turns.
// It lets Bash write to the working directory, --add-dir directories and its
// own temporary directory. The runtime's per-session Go build cache
// (TurnSpec.CacheDirectory, exported as GOCACHE) lives outside all three, so
// it is granted by name and nothing else is: without it `go test` cannot
// initialize its cache, and the turn cannot verify Go work (D-03).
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

// ClaudeArgs builds the argument list of one per-turn Claude process.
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
	var settings claudeSettings
	if spec.Access == AccessImplement || spec.Access == AccessReview {
		// Claude's own sandbox confines writes to the workspace and the
		// runtime's build cache and keeps the network closed; the unsandboxed
		// escape hatch stays disabled.
		sandbox, err := claudeSandboxSettings(spec.CacheDirectory)
		if err != nil {
			return nil, err
		}
		settings.Sandbox = sandbox
	}
	settings.SkillOverrides = spec.Launch.Native().SkillOverrides
	if !settings.empty() {
		encoded, err := settings.encode()
		if err != nil {
			return nil, err
		}
		args = append(args, "--settings", encoded)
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
		if err := team.ValidateEffort(team.HarnessClaude, spec.Effort); err != nil {
			return nil, err
		}
		args = append(args, "--effort", spec.Effort)
	}
	if spec.MaxBudgetUSD > 0 {
		// Rounded up to a cent so a sub-cent remainder never becomes "0".
		args = append(args, "--max-budget-usd", strconv.FormatFloat(math.Ceil(spec.MaxBudgetUSD*100)/100, 'f', 2, 64))
	}
	if spec.NativeSessionID != "" {
		if strings.HasPrefix(spec.NativeSessionID, "-") || strings.ContainsAny(spec.NativeSessionID, "\x00\r\n") {
			return nil, errors.New("invalid Claude session id")
		}
		args = append(args, "--resume", spec.NativeSessionID)
		if bootstrap := cmp.Or(spec.SessionInstructions, spec.Instructions); bootstrap != "" {
			// The same bootstrap the session was created with, so the resumed
			// process has the creating process's system prompt. It enters the
			// system prompt only, never the conversation history.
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

// writeClaudeMCPConfig writes the app's MCP server entry. Under LEAN the
// entry sets alwaysLoad, so Claude Code (2.1.332) sends the six collaboration
// tool schemas with the first request instead of deferring them behind a
// ToolSearch round-trip (AEP-09: request 1 of 7 only loaded these schemas).
func writeClaudeMCPConfig(directory, endpoint string, alwaysLoad bool) (string, error) {
	if err := validateMCPURL(endpoint); err != nil {
		return "", err
	}
	// Claude expands the literal environment placeholder at launch; the
	// plaintext token never goes into the config or process arguments.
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
		// Telemetry is optional. A configuration that fails validation is never
		// handed to the child (so the credential cannot reach an unvetted
		// endpoint) and the turn runs without it.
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
	// The transcript now holds every finished request. The last one finished
	// only if the turn reached its result; a cut-off request keeps its streamed
	// count, a lower bound.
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
	result TurnResult
	token  string
	emit   func(Event)
	seq    int
	// completed: the latest result is the end of the turn so far. A harness
	// that a background command or a wake-up calls back works on in the same
	// process and reports another result, so new work clears it (#185).
	completed bool
	// results are the distinct results of the turn, in order, and lines their
	// raw form, which identifies a replay. reopened and worked say that the
	// harness started again, or sent a new model request, since the last one.
	results          []claudeEvent
	lines            [][]byte
	reopened, worked bool
	// reported is the usage the results so far account for, and reportedOwn
	// that it is this turn's alone. unreported are the requests since.
	reported    []Usage
	reportedOwn bool
	unreported  map[string]bool
	resumed     bool
	// fresh: the process was started for this turn, so its invocation is the
	// turn. version is the Claude Code version its init event reported.
	// invocation records that scope() took the report as this invocation's
	// totals (see claudeInvocationTotals).
	fresh      bool
	version    string
	invocation bool
	// collaboration holds the ids of in-flight calls to this app's MCP tools.
	collaboration map[string]bool
	succeeded     int
	// requests holds the input counters of each main-thread model request of
	// this turn, by message id; resultInput holds the terminal event's. They
	// decide whether the terminal usage is scoped to this turn.
	requests    map[string]inputCounters
	models      map[string]string // model of each main-thread request, by message id
	resultInput *inputCounters
	modelInputs []inputCounters // per-model input counters of the terminal event
	// transcript follows Claude Code's session record for each request's final
	// output count, which stream events do not carry; nil reads none.
	// unsettled are the main-thread requests whose final count is not reported.
	transcript *claudeTranscript
	unsettled  []string
}

// inputCounters are the input-side counters a Claude request reports. Output
// is left out: stream events carry partial output counts.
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

// mainThreadRequest reads an assistant event of a main-thread request; nil for
// a subagent's request or an event without usage.
func mainThreadRequest(line []byte) *claudeAssistant {
	var event claudeAssistant
	if json.Unmarshal(line, &event) != nil || event.ParentToolUseID != nil || event.Message.ID == "" || event.Message.Usage == nil {
		return nil
	}
	return &event
}

// trackRequest records a main-thread request's input counters. A message is
// streamed as several events with the same id and usage; the last one wins.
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

// reportFinalOutputs reports, as request.final events, the final output count
// the transcript holds for each request whose count is not reported yet. It is
// called only when those requests have ended: before the first event of the
// next request is passed on, and after the process exited, where the last
// request counts only when the turn finished (includeLast). A request the
// transcript does not hold keeps its streamed count, a lower bound.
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

// keepObservedRequests records, for a turn that ended before its terminal
// report, the input counters of the main-thread requests it streamed. They are
// exact per request (the last event of a message wins), so their sum is a lower
// bound of the turn's usage and is marked partial. Streamed output counts are
// incomplete and the cost is not reported, so both stay unknown, except for
// what a result reported before the harness continued and was cut off.
func (s *claudeStream) keepObservedRequests() {
	if s.completed || len(s.requests) == 0 || len(s.results) == 0 && len(s.result.Usage) > 0 {
		return
	}
	byModel := map[string]*inputCounters{}
	var peak int64
	for id, r := range s.requests {
		peak = max(peak, r.total())
		if s.reportedOwn && !s.unreported[id] {
			continue // the reported usage holds it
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

// mainThreadModel is the one model the turn's main-thread requests used, or ""
// when they name none or several. Claude Code's "<synthetic>" messages (its
// own notices, with zero usage) are not model requests.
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

// turnScoped reports whether the terminal usage is exactly the sum of this
// turn's own requests. When it is, the usage belongs to this turn whatever the
// process did before; when it is not (a process-cumulative report, or requests
// the stream did not show), it does not, and must not be summed as if it did.
// AEP-08 Attempt 2: all three persistent Claude turns matched exactly.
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
	// The recorded figures come from modelUsage: its main-model entry must be
	// the same turn-scoped counters, not a total of its own.
	return slices.Contains(s.modelInputs, sum)
}

type claudeEvent struct {
	Type       string                     `json:"type"`
	SessionID  string                     `json:"session_id"`
	Subtype    string                     `json:"subtype"`
	Version    string                     `json:"claude_code_version"`
	IsError    bool                       `json:"is_error"`
	Result     string                     `json:"result"`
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
				// The requests before this one have ended, so Claude Code has written
				// their final usage: report it before this event settles them.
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

// finishResult reads one result. The first one ends the turn; a later one ends
// a continuation of it when the harness worked again in between. A replay of a
// known result changes nothing, and a different one without any work between is
// an error: the two contradict each other.
func (s *claudeStream) finishResult(line []byte, event claudeEvent) {
	if slices.ContainsFunc(s.lines, func(known []byte) bool { return bytes.Equal(known, line) }) {
		s.completed = !s.worked // a replayed start is undone by its replayed end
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
		s.result.NativeError = ErrBudgetReached // this result carries no text of its own
	case event.IsError || event.Subtype != "success":
		s.result.NativeError = nativeError("Claude turn failed", event.Result)
	}

	// The report of the whole turn replaces the one of the results before.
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

// modelInput reads the input counters of one modelUsage entry.
func modelInput(raw json.RawMessage) (inputCounters, bool) {
	var m struct {
		Input      int64 `json:"inputTokens"`
		CacheRead  int64 `json:"cacheReadInputTokens"`
		CacheWrite int64 `json:"cacheCreationInputTokens"`
	}
	err := json.Unmarshal(raw, &m)
	return inputCounters{Input: m.Input, CacheRead: m.CacheRead, CacheWrite: m.CacheWrite}, err == nil
}

// mergedReport combines the results of the turn into one report. Each result's
// usage covers only the work since the one before, so usage is added up. Its
// modelUsage and cost are running totals of the process (recorded with Claude
// Code 2.1.332: #185), so the last one stands for all. A version that reports
// them per result instead is recognised when they shrink, or when only their
// sum matches the turn's own requests; they are then added up too.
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
				return last // claudeUsage reports what is wrong with it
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
		whole.Usage, _ = json.Marshal(usage) // plain numbers always encode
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

// runningTotals reports whether no counter of the earlier report is missing
// from, or larger than in, the later one.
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

// onlySumMatches reports whether the turn's own requests equal one model's
// added-up reports and no model's last report.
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

// claudeInvocationTotals are the Claude Code versions whose modelUsage never
// includes an earlier turn of a resumed native session: in all nine retained
// 2.1.59 turns that resumed their session, the report is smaller than the
// turn before, and four equal the turn's own requests exactly (#125, M0.1).
// Whether 2.1.59 totals per process or per turn is not established (process
// reuse was not recorded for those turns), so the report is charged only for a
// turn whose process was started for it, where both readings give the turn's
// own usage. Recorded 2.1.329 and 2.1.332 report session totals instead. A
// version is added only with such evidence.
var claudeInvocationTotals = map[string]bool{"2.1.59": true}

// scope decides, from the turn's own requests, what the terminal report
// covers (D-18). The terminal usage is checked against the sum of the turn's
// main-thread requests; when they agree it is this turn's, and modelUsage is
// compared with it:
//   - equal: modelUsage is this turn's. An invocation that created the
//     session also starts the session's cumulative record.
//   - larger, from a process started for this turn by a Claude Code version
//     whose report never includes an earlier turn (claudeInvocationTotals):
//     modelUsage is this turn's, including requests the stream did not show.
//     It is kept as is.
//   - larger otherwise: modelUsage totals the session (a resumed per-turn
//     invocation of Claude Code 2.1.329 reports it so, with total_cost_usd). It
//     is marked cumulative, and the main model carries the verified per-turn
//     tokens.
//
// Without request evidence nothing is changed: the report keeps its
// invocation meaning, as before.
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
	// The main model is the one the turn's main-thread requests name: a
	// sub-agent's model can read more context. Without exactly one such model,
	// it is the one that read the most context; auxiliary models (summaries,
	// titles) read little.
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
		return usage // the terminal usage is not this turn's either: unproven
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
			// The report includes no earlier turn, and the process ran only
			// this turn: the work the stream did not show (a compaction, for
			// example) and every model's cost are the turn's own.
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
		return // Plain string content carries no tool blocks.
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
}

// plus adds two reports. A counter neither reports stays unknown.
func (c claudeCounters) plus(o claudeCounters) claudeCounters {
	c.Input, c.CacheRead, c.CacheWrite = addCounts(c.Input, o.Input), addCounts(c.CacheRead, o.CacheRead), addCounts(c.CacheWrite, o.CacheWrite)
	c.Output, c.Reasoning, c.Cost = addCounts(c.Output, o.Output), addCounts(c.Reasoning, o.Reasoning), addCounts(c.Cost, o.Cost)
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

// claudeUsage preserves the harness's per-model counters without assigning
// their scope. scope() later compares them with this turn's observed requests:
// recorded CLI versions have reported both invocation and session totals.
// Auxiliary model usage is available only in modelUsage.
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
	_ = resumed // Resume does not change Claude invocation usage semantics.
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

func negative(counters ...*int64) bool {
	for _, c := range counters {
		if c != nil && *c < 0 {
			return true
		}
	}
	return false
}
