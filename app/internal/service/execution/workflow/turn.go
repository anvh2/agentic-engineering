package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/environment"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"

	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"

	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
)

// turn runs one native turn of a participant. Pending Director comments for the
// participant travel in the prompt and are restored when the turn fails. After
// every assignee turn the actual worktree change is captured. continued, when
// not empty, is a shorter prompt that relies on the participant's native
// session; it replaces prompt only when that session will be resumed.
func (s *Service) turn(ctx context.Context, e *execution, p *participant, phase workflowapi.Phase, purpose, prompt, continued string) (result runtimeapi.TurnReport, resultErr error) {
	logger := s.log.WithName("Service.turn").WithValues("issue_id", e.request.IssueID, "agent_id", p.profile.ID, "purpose", purpose)
	var none runtimeapi.TurnReport
	if err := s.progress(e, phase, fmt.Sprintf("%s: %s", p.profile.Name, purpose)); err != nil {
		return none, err
	}
	trace := s.traceAttempt(e)
	e.turnSeq++
	turnKey := "turn:" + strconv.Itoa(e.turnSeq)
	turnStarted := time.Now()
	turnParent := e.span
	if turnParent == nil {
		turnParent = e.runSpan
	}
	profile := s.launcher.Profile(ctx, p.profile.Harness)
	turnSpan := trace.Start(turnParent, "AGENT", "agent.turn", observability.SourceAeRuntime, turnKey, map[string]string{
		"phase": string(phase), "purpose": strings.ReplaceAll(purpose, " ", "_"), "duty": strings.ToUpper(string(p.duty)),
		"harness": identifierOr(p.profile.Harness, "unknown"), "native_profile": string(profile),
	})
	defer turnSpan.End(observability.SpanStatusFailed, map[string]string{"error_code": "FAILED"}) // no-op once the turn is recorded
	binary, model, err := s.harness(ctx, p.profile.Harness, p.profile.Model)
	if err != nil {
		logger.Error(err, "Harness")
		s.recordModelRejection(e, p, err)
		return none, fmt.Errorf("%s: %w", p.profile.Name, err)
	}
	launch, err := s.launcher.Config(ctx, p.profile, binary.Kind, profile)
	if err != nil {
		logger.Error(err, "LaunchConfig")
		return none, fmt.Errorf("%s: %w", p.profile.Name, err)
	}
	budgetCap, err := s.budgetGate(ctx, e, trace, turnSpan, p.profile.Harness)
	if err != nil {
		return none, err
	}
	simulated := binary.Simulated()
	agentSnapshot := trace.Agent(p.profile.ID, p.profile.Role, p.profile.Harness)
	dirs := make([]string, 0, len(e.checkouts))
	for _, c := range e.checkouts {
		if err := c.VerifyBinding(ctx); err != nil {
			return none, fmt.Errorf("%w: %w", erp.IssueWorkspaceChanged, err)
		}
		if p.duty == runtimemodel.DutyAssignee && e.request.CommitPolicy == workmodel.NoCommits {
			if err := c.VerifyNoCommits(ctx); err != nil {
				return none, fmt.Errorf("%w: %w", erp.IssueCommitPolicy, err)
			}
		}
		dirs = append(dirs, c.Dir)
	}
	selectSpan := trace.Start(turnSpan, "KNOWLEDGE", "knowledge.select", observability.SourceAeRuntime, turnKey+":knowledge", nil)
	knowledge, err := s.turnKnowledge(ctx, e, p, dirs, purpose)
	selectSpan.End(spanStatus(err), errorAttributes(err))
	if err != nil {
		logger.Error(err, "Knowledge")
		return none, fmt.Errorf("%w: %s: %w", erp.KnowledgeFailed, p.profile.Name, err)
	}
	if knowledge.Release != nil {
		defer func() {
			if err := knowledge.Release(); err != nil {
				logger.Error(err, "Knowledge.Release")
				resultErr = errors.Join(resultErr, fmt.Errorf("release knowledge: %w", err))
			}
		}()
	}
	s.mu.Lock()
	comments := slices.Clone(e.pending[p.duty])
	snap := e.contextSnapshots[p.duty]
	s.mu.Unlock()
	instructionText := instructions(e, p, knowledge, snap)
	// A resumed native session already holds its bootstrap, the objective and
	// its earlier turns, so it gets only what is new (M1 incremental context).
	resumes := s.resumesSession(ctx, p, binary, launch, instructionText)
	if continued != "" && resumes {
		prompt = continued
	}
	addDirs := slices.Clone(dirs[1:])
	parts := []promptPart{newPromptPart("phase_prompt", "phase prompt for "+purpose, prompt)}
	// appendPart grows the prompt and records the addition as its own measured
	// component, so a turn's context can be explained part by part.
	appendPart := func(key, reason, text string) {
		prompt += text
		parts = append(parts, newPromptPart(key, reason, text))
	}
	if knowledge.Directory != "" {
		addDirs = append(addDirs, knowledge.Directory)
		appendPart("knowledge_directory", "run-scoped on-demand knowledge location", "\n\nOn-demand knowledge is available for this turn in: "+knowledge.Directory+". The index lists the resolved file path of each document; open that path directly instead of listing or searching the directory.")
	}

	selected := snap
	selected.LoadedDocuments = slices.Clone(knowledge.Loaded)
	selected.AvailableDocuments = slices.Clone(knowledge.Available)
	selected.KnowledgeIndex = knowledge.Index
	if knowledge.Index != "" && knowledge.Index != snap.KnowledgeIndex {
		appendPart("discovery_index_update", "the knowledge index changed since the session bootstrap", "\n\nCurrent on-demand discovery index (read only relevant documents):\n"+knowledge.Index)
	}
	if !resumes {
		appendPart("objective_context", "the objective, for a native session that does not hold it yet", objectiveContext(e))
	}
	if text := environment.Prompt(p.searchPath, e.checkouts, e.request.Title, e.request.Description); text != "" {
		appendPart("environment_limits", "what the worktrees lack for their checks", text)
	}
	if profile == configuration.NativeProfileLean {
		appendPart("lean_read_guidance", "scoped reads", "\n\nUse filtered CLI searches and scoped file ranges. Open only relevant on-demand knowledge.")
	}
	if e.view.Attempt > e.firstAttempt() {
		appendPart("recovery_checkpoint", "retry in existing worktrees: changed files and reviewed state only", recoveryPrompt(e))
	}
	if len(comments) > 0 {
		bodies := make([]string, len(comments))
		for i, m := range comments {
			bodies[i] = m.Body
		}
		appendPart("director_messages", "Director messages pending for this duty", "\n\nDirector message(s) for you. Address them and reply with send_message to \"human\":\n- "+strings.Join(bodies, "\n- "))
	}
	fetched, err := s.unreadPart(ctx, e, p, purpose, comments, appendPart)
	if err != nil {
		return none, err
	}
	access := agent.AccessImplement
	if p.duty == runtimemodel.DutyReviewer {
		access = agent.AccessReview
	}

	var turnID string
	meter := agent.NewContextMeter(knowledge.Index)
	requests := newRequestTracer(turnSpan.EventOnce, agent.NewRequestLedger())
	meter.Metrics.BootstrapBytes = len(instructionText)
	meter.Metrics.PhasePromptBytes = len(prompt)
	meter.Metrics.RoleBytes = len(snap.RoleInstructions)
	meter.Metrics.KnowledgeBytes = len(snap.BootstrapContent)
	meter.Metrics.IndexBytes = len(snap.KnowledgeIndex)
	meter.Metrics.ConfigurationBytes = len(snap.EffectiveInstructions) - meter.Metrics.RoleBytes - meter.Metrics.KnowledgeBytes - meter.Metrics.IndexBytes
	meter.Metrics.SelectedDocuments = len(selected.LoadedDocuments)
	meter.Metrics.AvailableDocuments = len(selected.AvailableDocuments)
	traceContext(trace, selectSpan, selected, meter.Metrics, true)
	observer := agent.NewObserver(agent.Kind(strings.ToUpper(p.profile.Harness)))
	turnSpan.Event("effort.requested", map[string]string{
		"configured_effort": identifierOr(p.profile.Effort, "default"),
		"requested_effort":  identifierOr(p.profile.Effort, "default"),
		"effective_effort":  "UNAVAILABLE", "evidence": "AE_RUNTIME",
	})
	stopHeartbeat := s.startHeartbeat(ctx, e)
	turnCtx, guard := guardTurn(ctx, agent.Kind(strings.ToUpper(p.profile.Harness)), s.limits)
	turnRequest := runtimeapi.TurnRequest{
		ParticipantID: p.id,
		Trigger:       runtimeapi.TriggerHuman,
		Prompt:        prompt,
		Instructions:  instructionText,
		Binary:        binary,
		Access:        access,
		AddDirs:       addDirs,
		LeaseFiles:    e.leases,
		Traceparent:   trace.Traceparent(turnSpan),
		OnSession:     func(id string) { trace.BindSession(turnSpan, id) },
		MaxBudgetUSD:  budgetCap,
		Effort:        p.profile.Effort,
		Launch:        launch,
		Binding: runtimemodel.RunBinding{
			ExecutionUID:      e.uid,
			Attempt:           e.view.Attempt,
			Purpose:           purpose,
			AdditionalDirs:    slices.Clone(dirs[1:]),
			KnowledgeRevision: knowledge.Revision,
			Model:             model,
			Effort:            p.profile.Effort,
			AssignedGroups:    append([]string{}, p.profile.AssignedGroups...),
		},
		OnStart: func(id, sessionID string) error {
			turnID = id
			s.mu.Lock()
			defer s.mu.Unlock()
			run := workflowapi.Run{
				TurnID:            id,
				Attempt:           e.view.Attempt,
				Context:           meter.Metrics,
				Duty:              p.duty,
				AgentID:           p.profile.ID,
				AgentName:         p.profile.Name,
				Harness:           p.profile.Harness,
				Purpose:           purpose,
				RequestedModel:    model,
				ConfiguredEffort:  p.profile.Effort,
				RequestedEffort:   p.profile.Effort,
				EffortCheck:       agent.ModelUnavailable,
				NativeProfile:     profile,
				BinaryVersion:     binary.Version,
				State:             "RUNNING",
				StartedAt:         now(),
				Usage:             []workflowapi.Usage{},
				KnowledgeVersion:  knowledge.Version,
				KnowledgeRevision: knowledge.Revision,
			}
			e.view.Runs = append(e.view.Runs, run)
			s.recordLocked(e, "run", p.profile.Name, fmt.Sprintf("Started %s run on %s", purpose, p.profile.Harness))
			return s.persistLocked(e)
		},
		OnEvent: func(event agent.Event) error {
			event = agent.DecodeEvent(event)
			if event.Type == "context.launch" {
				var launch struct {
					Resumed  bool `json:"resumed"`
					Injected int  `json:"injected"`
				}
				if json.Unmarshal(event.Raw, &launch) == nil {
					meter.Metrics.Resumed = launch.Resumed
					meter.Metrics.InjectedBootstrapBytes = launch.Injected
					if !launch.Resumed {
						meter.Metrics.InjectedDocuments = len(snap.LoadedDocuments)
					}
				}
			}
			if event.NativeID != "" {
				// A new native thread learns its ID here; binding is idempotent.
				trace.BindSession(turnSpan, event.NativeID)
			}
			if observed, ok := agent.ObservedModel(event); ok {
				s.recordEffectiveModel(e, p, turnID, turnSpan, model, binary.Version, observed)
			}
			if observed, ok := agent.ObservedEffort(event); ok {
				s.recordEffectiveEffort(e, p, turnID, turnSpan, p.profile.Effort, observed)
			}
			meter.Observe(event)
			requests.observe(event)
			s.mu.Lock()
			for i := range e.view.Runs {
				if e.view.Runs[i].TurnID == turnID {
					e.view.Runs[i].Context = meter.Metrics
				}
			}
			e.unsaved = true // counters move, and the model or effort may be new
			s.mu.Unlock()
			if event.Type == "context.launch" {
				return nil
			}
			observations := observer.Observe(event)
			guard.observe(event, observations)
			payload, err := json.Marshal(append([]agent.Observation{}, observations...))
			if err != nil {
				return err
			}
			s.observed(e, p, turnID, event.Seq, observations)
			entry := wfmodel.ExecutionEvent{
				TurnID:   turnID,
				Sequence: event.Seq,
				Kind:     event.Type,
				Payload:  string(payload),
				At:       now(),
			}
			// Terminal provider events can arrive while cancellation drains the native stream.
			eventCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), checkpointTimeout)
			defer cancel()
			return s.events.Enqueue(eventCtx, entry)
		},
		BeforeFinish: s.events.Flush,
	}
	report, err := s.turns.RunTurn(turnCtx, turnRequest)
	stopHeartbeat()
	stopped := guard.end()
	if err != nil {
		logger.Error(err, "Turns.RunTurn")
	}
	if report.State == "SUCCEEDED" || ctx.Err() != nil {
		stopped = nil // the turn finished first, or the Director stopped it
	}
	if stopped != nil {
		report.Error = stopped.Error()
		// The trace takes identifiers only; the sentence with the detail is in report.Error.
		limit := strings.ReplaceAll(stopped.limit, " ", "_")
		turnSpan.Event("turn.limit", map[string]string{"limit": limit, "evidence": "AE_RUNTIME"})
	}
	err = errors.Join(err, s.finishRun(e, p, turnID, report, err))
	turnState := report.State
	if err != nil && turnState == "" {
		turnState = "FAILED"
	}
	s.traceTurnOutcome(ctx, e, trace, turnSpan, selectSpan, turnKey, turnID, agentSnapshot, string(phase), simulated, turnStarted, meter, requests, turnState,
		turnContext{parts: parts, fingerprint: contextFingerprint(instructionText, prompt)}, selected, snap)

	var captureErr error
	if p.duty == runtimemodel.DutyAssignee {
		// Capture partial work even when the turn was stopped or failed.
		captureCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), captureTimeout)
		defer cancel()
		captureErr = s.capture(captureCtx, e)
	}
	if stopped != nil {
		err = errors.Join(stopped, err)
	}
	if err == nil && report.State != "SUCCEEDED" {
		failure := erp.IssueNativeRunFailed
		switch {
		case report.ModelRejected:
			failure = erp.IssueModelUnavailable
		case report.BudgetReached:
			failure = erp.TurnBudgetReached
		}
		err = fmt.Errorf("%w: %s", failure, report.Error)
	}
	// A turn the Director or a shutdown interrupted never failed the delivery:
	// the messages stay queued for the next turn.
	if err != nil && ctx.Err() == nil && report.State != "INTERRUPTED" {
		s.settleDeliveries(ctx, p, comments, collmodel.MessageDeliveryFailed, turnID, PublicError(err).Error())
	}
	if err != nil {
		return report, fmt.Errorf("%s %s run did not succeed: %w", p.profile.Name, purpose, err)
	}
	if fetched > 0 {
		// The unread messages reached the agent in its prompt; record that, as
		// the read_messages call they replace would have. A failure only means
		// they are shown again next turn.
		markCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), checkpointTimeout)
		defer cancel()
		if markErr := s.mailbox.MarkFetched(markCtx, p.id, fetched); markErr != nil {
			logger.Error(markErr, "MarkFetched")
		}
	}
	if len(comments) > 0 {
		s.settleDeliveries(ctx, p, comments, collmodel.MessageDeliveryDelivered, turnID, "")
		s.mu.Lock()
		e.pending[p.duty] = e.pending[p.duty][len(comments):]
		err = s.persistLocked(e)
		s.mu.Unlock()
	}
	return report, errors.Join(captureErr, err)
}

// observed adds native actions to the execution while the turn runs.
// recordEffectiveModel keeps what the native stream says it ran next to what
// was requested. A mismatch is a warning, never a failure: the harness chose
// the model, and the Director needs to know that the Team profile was not
// honoured (audit finding F-04). Evidence is OBSERVED from the init event.
func (s *Service) recordEffectiveModel(e *execution, p *participant, turnID string, span *tracing.Span, requested, binaryVersion, observed string) {
	check := agent.CheckModel(requested, observed)
	s.mu.Lock()
	for i := range e.view.Runs {
		if e.view.Runs[i].TurnID == turnID {
			e.view.Runs[i].EffectiveModel, e.view.Runs[i].ModelCheck = observed, check
		}
	}
	if check == agent.ModelMismatch {
		s.recordLocked(e, "model", "Runtime", fmt.Sprintf("%s ran %s but %s was requested", p.profile.Name, observed, requested))
	}
	s.mu.Unlock()
	span.Event("model.effective", map[string]string{
		"requested_model": identifierOr(requested, "default"), "effective_model": identifierOr(observed, "unknown"),
		"check": check, "binary_version": identifierOr(binaryVersion, "unknown"), "evidence": "OBSERVED",
	})
}

func (s *Service) recordEffectiveEffort(e *execution, p *participant, turnID string, span *tracing.Span, requested, observed string) {
	check := agent.CheckEffort(requested, observed)
	s.mu.Lock()
	for i := range e.view.Runs {
		if e.view.Runs[i].TurnID == turnID {
			e.view.Runs[i].EffectiveEffort, e.view.Runs[i].EffortCheck = observed, check
		}
	}
	if check == agent.ModelMismatch {
		s.recordLocked(e, "effort", "Runtime", fmt.Sprintf("%s ran effort %s but %s was requested", p.profile.Name, observed, requested))
	}
	s.mu.Unlock()
	span.Event("effort.effective", map[string]string{
		"requested_effort": identifierOr(requested, "default"), "effective_effort": observed,
		"check": check, "evidence": "OBSERVED",
	})
}

func (s *Service) observed(e *execution, p *participant, turnID string, sequence int, observations []agent.Observation) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.appendObservations(e, p, turnID, sequence, now(), observations) {
		s.changedLocked(e)
	}
}

func (s *Service) appendObservations(e *execution, p *participant, turnID string, sequence int, at string, observations []agent.Observation) bool {
	for i := range e.view.Runs {
		if e.view.Runs[i].TurnID == turnID {
			if sequence <= e.view.Runs[i].Events {
				return false
			}
			e.view.Runs[i].Events = sequence
			e.unsaved = true
		}
	}
	for _, o := range observations {
		if o.Kind == agent.ObservedCommand || (o.Kind == agent.ObservedDenied && o.Command != "") {
			executed := workflowapi.Command{
				TurnID:     turnID,
				Duty:       p.duty,
				AgentName:  p.profile.Name,
				Command:    o.Command,
				ExitCode:   o.ExitCode,
				Failed:     o.Failed,
				Succeeded:  o.Succeeded,
				Background: o.Background,
				Test:       o.Kind == agent.ObservedCommand && isTestCommand(o.Command),
				Output:     o.Output,
				At:         at,
				Source:     o.Source,
				BatchIndex: o.BatchIndex,
				BatchSize:  o.BatchSize,
			}
			e.view.Commands = append(e.view.Commands, executed)
			if over := len(e.view.Commands) - maxCommands; over > 0 {
				e.view.Commands = slices.Delete(e.view.Commands, 0, over)
			}
		}
		s.recordLocked(e, string(o.Kind), p.profile.Name, describe(o))
		e.view.Activity[len(e.view.Activity)-1].At = at
	}
	return len(observations) > 0
}

func (s *Service) finishRun(e *execution, p *participant, turnID string, report runtimeapi.TurnReport, runErr error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, message := report.State, report.Error
	if runErr != nil {
		state, message = "FAILED", erp.IssueExecutionFailed.Error()
	}
	for i := range e.view.Runs {
		run := &e.view.Runs[i]
		if run.TurnID != turnID {
			continue
		}
		run.State, run.Error, run.EndedAt = state, message, now()
		if run.ModelCheck == "" {
			run.ModelCheck = agent.ModelUnavailable // the stream never named a model
		}
		run.FinalText, run.ToolFailures = report.FinalText, report.ToolFailures
		run.EvidencePath, run.EvidenceSHA256 = report.EvidencePath, report.EvidenceSHA256
		run.NativeSessionID = report.NativeSessionID
		run.Transport = report.Transport
		run.CommandTelemetry, run.CommandTelemetryReason = report.CommandTelemetry, report.CommandTelemetryReason
		run.CommandsReconciled = report.CommandsReconciled
	}
	if note := commandTelemetryNote(p.profile.Name, report); note != "" {
		s.recordLocked(e, "telemetry", "Runtime", note)
	}
	text := "Run " + state
	if message != "" {
		text += ": " + message
	}
	s.recordLocked(e, "run", p.profile.Name, text)
	return s.persistLocked(e)
}
