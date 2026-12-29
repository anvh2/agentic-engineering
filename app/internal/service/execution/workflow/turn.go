package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	observability "github.com/anvh2/agentic-engineering/app/api/observability"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/environment"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
)

// turn runs one native turn. When the harness no longer holds the session it
// was asked to resume, it refused before any work, so the turn runs once more
// in a new session, which gets the objective and the checkpoint instead.
func (s *service) turn(ctx context.Context, e *execution, m *member, detail, purpose, prompt, continued string) (exemodels.TurnReport, error) {
	report, err := s.nativeTurn(ctx, e, m, detail, purpose, prompt, continued)
	if err == nil || !report.SessionMissing || ctx.Err() != nil {
		return report, err
	}
	s.notice(ctx, e, "session-replaced-"+strconv.FormatInt(report.TurnID, 10), m.agent.Name+"'s harness no longer holds the session this work was in. "+
		"The turn runs again in a new session, which receives the objective and a checkpoint of the work so far")
	return s.nativeTurn(ctx, e, m, detail, purpose, prompt, continued)
}

func (s *service) nativeTurn(ctx context.Context, e *execution, m *member, detail, purpose, prompt, continued string) (result exemodels.TurnReport, resultErr error) {
	logger := s.log.WithName("Workflow.turn").WithValues("issue_id", e.row.IssueID, "agent_id", m.agent.ID, "purpose", purpose)
	var none exemodels.TurnReport
	if err := s.progress(e, models.ExecutionPhaseRunning, detail); err != nil {
		return none, err
	}
	trace := s.traceAttempt(e)
	turnKey := s.turnKey(e)
	turnParent := e.span
	if turnParent == nil {
		turnParent = e.runSpan
	}
	profile := s.launcher.Profile(ctx, m.agent.Harness)
	identity := map[string]string{
		"phase": detail, "purpose": strings.ReplaceAll(purpose, " ", "_"), "duty": string(m.duty),
		"harness": string(m.agent.Harness), "native_profile": string(profile), "turn_key": turnKey,
		"agent": identifierOr(m.agent.Username, "unknown"), "role": identifierOr(m.agent.Role.Name, "unknown"),
		"ordinal": strconv.Itoa(trace.Ordinal(turnKey)),
	}
	turnSpan := trace.Start(turnParent, turnSpanKind, "agent.turn", observability.SourceAeRuntime, turnKey, identity)
	defer turnSpan.End(observability.SpanStatusFailed, map[string]string{"error_code": "FAILED"})
	binary, model, err := s.harness(ctx, m.agent.Harness, m.agent.Model)
	if err != nil {
		logger.Error(err, "Harness")
		return none, fmt.Errorf("%s: %w", m.agent.Name, err)
	}
	launch, err := s.launcher.Config(ctx, m.agent, binary.Kind, profile)
	if err != nil {
		logger.Error(err, "Launcher.Config")
		return none, fmt.Errorf("%s: %w", m.agent.Name, err)
	}
	// The effective launch is evidence of what Antra changed in this native
	// session, and an exclusion the harness cannot enforce is said, not hidden.
	turnSpan.Event("launch.effective", launchEvidence(launch))
	budgetCap, err := s.budgetGate(ctx, e, trace, turnSpan, m.agent.Harness)
	if err != nil {
		return none, err
	}
	dirs := make([]string, 0, len(e.checkouts))
	for _, c := range e.checkouts {
		if err := c.VerifyBinding(ctx); err != nil {
			return none, fmt.Errorf("%w: %w", erp.IssueWorkspaceChanged, err)
		}
		if m.duty == models.DutyAssignee && e.row.Metadata.Request.CommitPolicy == models.CommitPolicyNoCommits {
			if err := c.VerifyNoCommits(ctx); err != nil {
				return none, fmt.Errorf("%w: %w", erp.IssueCommitPolicy, err)
			}
		}
		dirs = append(dirs, c.Dir)
	}
	selectSpan := trace.Start(turnSpan, "KNOWLEDGE", "knowledge.select", observability.SourceAeRuntime, turnKey+":knowledge", nil)
	preview, err := s.builder.Build(ctx, s.contextSource(e, m, purpose, s.manifestFirst(ctx)))
	if err == nil {
		err = preview.KnowledgeProblem
	}
	selectSpan.End(spanStatus(err), errorAttributes(err))
	if err != nil {
		logger.Error(err, "ContextBuilder.Build")
		return none, fmt.Errorf("%w: %s: %w", erp.KnowledgeFailed, m.agent.Name, err)
	}
	if preview.Release != nil {
		defer func() {
			if err := preview.Release(); err != nil {
				logger.Error(err, "Knowledge.Release")
				resultErr = errors.Join(resultErr, fmt.Errorf("release knowledge: %w", err))
			}
		}()
	}
	pending, err := s.pendingByDuty(ctx, e)
	if err != nil {
		return none, err
	}
	comments := pending[m.duty]
	frozen := m.row.Metadata.Context
	instructionText := m.row.Metadata.ContextText
	adopts := e.row.Metadata.SessionFrom[m.duty]
	if adopts != 0 {
		if err := s.runtime.AdoptSession(ctx, adopts, m.row.ID); err != nil {
			return none, fmt.Errorf("continue the session of %s: %w", m.agent.Name, err)
		}
	}
	resumes := s.resumesSession(ctx, m, binary, launch)
	if continued != "" && resumes {
		prompt = continued
	}
	addDirs := slices.Clone(dirs[1:])
	parts := []promptPart{newPromptPart("phase_prompt", "phase prompt for "+purpose, prompt)}
	appendPart := func(key, reason, text string) {
		prompt += text
		parts = append(parts, newPromptPart(key, reason, text))
	}
	if preview.Directory != "" {
		addDirs = append(addDirs, preview.Directory)
		appendPart("knowledge_directory", "run-scoped on-demand knowledge location", "\n\nOn-demand knowledge is available for this turn in: "+preview.Directory+". The index lists the resolved file path of each document; open that path directly instead of listing or searching the directory.")
	}
	if preview.KnowledgeIndex != "" && preview.KnowledgeIndex != frozen.KnowledgeIndex {
		appendPart("discovery_index_update", "the knowledge index changed since the session bootstrap", "\n\nCurrent on-demand discovery index (read only relevant documents):\n"+preview.KnowledgeIndex)
	}
	if !resumes {
		appendPart("objective_context", "the objective, for a native session that does not hold it yet", objectiveContext(e))
	} else if slices.Contains(e.row.Metadata.ObjectiveChangedFor, m.duty) {
		appendPart("objective_update", "the Director changed the objective this session holds", objectiveUpdate+objectiveContext(e))
	}
	request := e.row.Metadata.Request
	if text := environment.Prompt(m.searchPath, e.checkouts, request.Title, request.Description); text != "" {
		appendPart("environment_limits", "what the worktrees lack for their checks", text)
	}
	goWork := workspace.GoWork(dirs)
	if goWork != nil {
		appendPart("go_workspace", "Go modules of several worktrees are joined", "\n\nGo commands run with GOWORK set to a workspace that joins the Go modules of this issue's worktrees, so each module builds against the others' changes. Set GOWORK=off to build one module on its own.")
	}
	if profile == models.NativeProfileLean {
		appendPart("lean_read_guidance", "scoped reads", "\n\nUse filtered CLI searches and scoped file ranges. Open only relevant on-demand knowledge.")
	}
	lineage, err := s.lineage(ctx, e.row)
	if err != nil {
		return none, fmt.Errorf("read the earlier executions: %w", err)
	}
	var recorded history
	if !resumes || purpose == purposeReview {
		if recorded, err = s.history(ctx, lineage); err != nil {
			return none, fmt.Errorf("read the work so far: %w", err)
		}
	}
	switch {
	case !resumes && recorded.worked(m.duty):
		text, err := s.checkpoint(ctx, e, m, lineage, recorded)
		if err != nil {
			return none, err
		}
		appendPart("recovery_checkpoint", "the work so far, for a session that was not part of it", text)
	case resumes && adopts != 0:
		appendPart("recovery_checkpoint", "the same session goes on in a new execution", continuedPrompt(e, m))
	case e.attempt.Number > e.firstAttempt():
		appendPart("recovery_checkpoint", "retry in existing worktrees: changed files and reviewed state only", recoveryPrompt(e))
	}
	listed := ""
	if !resumes {
		listed = listedContext(e.row.Metadata.Request.Context, recorded.turns, m.duty)
	}
	if resumes && adopts != 0 {
		held, err := s.heldManifest(ctx, adopts, lineage)
		if err != nil {
			return none, err
		}
		listed = changedContext(held, e.row.Metadata.Request.Context)
	}
	if listed != "" {
		appendPart("context_manifest", "references to the context listed for the issue, which this session was not given yet", listed)
	}
	if purpose == purposeReview {
		checks := recorded.checks(e.row.Metadata.Submission)
		appendPart("observed_checks", "the runtime's own record of the checks, beside the assignee's claims", verificationText(checks))
		if text := reviewEvidenceCandidates(recorded, checks, e.row.Metadata.Trees, e.row.Metadata.Repositories); text != "" {
			appendPart("revision_evidence", "check observations matching the current review checkpoint", text)
		}
	}
	if len(comments) > 0 {
		bodies := make([]string, len(comments))
		for i, message := range comments {
			bodies[i] = leadLabel(message) + message.Content
			if message.ExecutionID != nil && *message.ExecutionID != e.row.ID {
				notice := carriedNotice
				if slices.ContainsFunc(lineage, func(row models.Execution) bool { return row.ID == *message.ExecutionID }) {
					notice = inheritedNotice
				}
				bodies[i] = notice + leadLabel(message) + message.Content
			}
		}
		intro := "\n\nDirector message(s) for you. Address them and reply with send_message to \"human\":\n- "
		if slices.ContainsFunc(comments, leadMessage) {
			intro = "\n\nMessage(s) for you. A message names its sender; one from the Lead carries none of the Director's authority (no acceptance, delivery choice or objective change). Address them within your duty and reply with send_message to \"human\":\n- "
		}
		appendPart("director_messages", "Director and Lead messages pending for this duty", intro+strings.Join(bodies, "\n- "))
	}
	fetched, err := s.unreadPart(ctx, e, m, purpose, comments, appendPart)
	if err != nil {
		return none, err
	}
	access := agent.AccessImplement
	if m.duty == models.DutyReviewer {
		access = agent.AccessReview
	}

	observed := &turnObservation{
		meter:     agent.NewContextMeter(preview.KnowledgeIndex),
		requests:  newRequestTracer(turnSpan.EventOnce, agent.NewRequestLedger()),
		observer:  agent.NewObserver(binary.Kind),
		span:      turnSpan,
		knowledge: selectSpan,
		trace:     trace,
		started:   time.Now(),
		simulated: binary.Simulated(),
		preview:   preview,
		frozen:    frozen,
		parts:     parts,
	}
	if listed != "" {
		observed.listed = entriesOf(e.row.Metadata.Request.Context)
	}
	observed.prefill(instructionText, prompt)
	traceContext(trace, selectSpan, preview, observed.meter.Metrics, true)
	turnSpan.Event("effort.requested", map[string]string{
		"configured_effort": identifierOr(m.agent.Effort, "default"),
		"requested_effort":  identifierOr(m.agent.Effort, "default"),
		"effective_effort":  "UNAVAILABLE", "evidence": "AE_RUNTIME",
	})
	turnCtx, guard := guardTurn(ctx, binary.Kind, s.limits)
	var turnID int64
	checkSamples := newCheckSampler()
	turnRequest := exemodels.TurnRequest{
		ParticipantID:  m.row.ID,
		AttemptID:      e.attempt.ID,
		Trigger:        triggerOf(purpose),
		Prompt:         prompt,
		Model:          model,
		Effort:         m.agent.Effort,
		AssignedGroups: slices.Clone(m.agent.Metadata.AssignedGroups),
		Binary:         binary,
		Access:         access,
		AddDirs:        addDirs,
		Worktrees:      dirs,
		GoWork:         goWork,
		LeaseFiles:     e.leases,
		Traceparent:    trace.Traceparent(turnSpan),
		OnSession:      func(id string) { trace.BindSession(turnSpan, id) },
		MaxBudgetUSD:   budgetCap,
		Launch:         launch,
		OnStart: func(id, _ int64) error {
			turnID, e.dispatched = id, true
			s.notify(e.row.IssueID)
			return nil
		},
		OnEvent: func(event agent.Event) error {
			event = agent.DecodeEvent(event)
			observed.observe(event)
			s.checkRequested(ctx, e, m, turnSpan, turnID, model, binary.Version, event)
			if event.Type == "context.launch" {
				return nil
			}
			observations := observed.observer.Observe(event)
			guard.observe(event, observations)
			entry := models.ExecutionEvent{
				TurnID:     turnID,
				Sequence:   event.Seq,
				Kind:       event.Type,
				Payload:    observationsOf(observations),
				OccurredAt: time.Now().UTC(),
			}
			eventCtx, cancel := s.checkpointContext(ctx)
			defer cancel()
			if m.duty == models.DutyAssignee && !binary.Simulated() {
				running := guard.runningTools()
				s.captureCheckStart(eventCtx, e, checkSamples, event, running)
				s.captureCheckResult(eventCtx, e, checkSamples, observations, entry.Payload, running)
			}
			if err := s.events.Enqueue(eventCtx, entry); err != nil {
				return err
			}
			if len(observations) > 0 {
				s.notify(e.row.IssueID)
			}
			return nil
		},
		BeforeFinish: func(ctx context.Context) error { return s.events.FlushTurn(ctx, turnID) },
	}
	report, err := s.turns.RunTurn(turnCtx, turnRequest)
	stopped := guard.end()
	if err != nil {
		logger.Error(err, "Turns.RunTurn")
	}
	if report.Status == models.TurnStatusSucceeded || ctx.Err() != nil {
		stopped = nil
	}
	if stopped != nil {
		report.Error = stopped.Error()
		turnSpan.Event("turn.limit", map[string]string{"limit": strings.ReplaceAll(stopped.limit, " ", "_"), "evidence": "AE_RUNTIME"})
	}
	status := report.Status
	if err != nil && status == "" {
		status = models.TurnStatusFailed
	}
	if note := commandTelemetryNote(m.agent.Name, report); note != "" && turnID != 0 {
		s.notice(ctx, e, "telemetry-"+strconv.FormatInt(turnID, 10), note)
	}
	s.traceTurnOutcome(ctx, e, observed, turnID, status, contextFingerprint(instructionText, prompt))
	s.notify(e.row.IssueID)

	var captureErr error
	if m.duty == models.DutyAssignee {
		captureCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), captureTimeout)
		defer cancel()
		captureErr = s.capture(captureCtx, e)
	}
	if stopped != nil {
		err = errors.Join(stopped, err)
	}
	if err == nil && report.Status != models.TurnStatusSucceeded {
		failure := erp.IssueNativeRunFailed
		if report.ModelRejected {
			failure = erp.IssueModelUnavailable
		} else if report.ProviderLimited {
			failure = erp.IssueProviderLimited
		} else if report.ProviderUnavailable {
			failure = erp.IssueProviderUnavailable
		} else if report.BudgetReached {
			failure = erp.TurnBudgetReached
		}
		err = fmt.Errorf("%w: %s", failure, report.Error)
	}
	if err != nil && ctx.Err() == nil && report.Status != models.TurnStatusInterrupted && turnID != 0 {
		s.settleDeliveries(ctx, m, comments, models.MessageDeliveryFailed, turnID, PublicError(err).Error())
	}
	if err != nil {
		return report, fmt.Errorf("%s %s run did not succeed: %w", m.agent.Name, purpose, err)
	}
	if fetched > 0 {
		markCtx, cancel := s.checkpointContext(ctx)
		defer cancel()
		if err := s.mailbox.MarkFetched(markCtx, m.row.ID, fetched); err != nil {
			logger.Info("read cursor not advanced", "error", err.Error())
		}
	}
	s.settleDeliveries(ctx, m, comments, models.MessageDeliveryDelivered, turnID, "")
	return report, errors.Join(captureErr, s.caughtUp(e, m.duty))
}

// caughtUp records that the member's session holds the current objective and
// knows that the work was continued.
func (s *service) caughtUp(e *execution, duty models.Duty) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	metadata := &e.row.Metadata
	if !slices.Contains(metadata.ObjectiveChangedFor, duty) && metadata.SessionFrom[duty] == 0 {
		return nil
	}
	metadata.ObjectiveChangedFor = slices.DeleteFunc(slices.Clone(metadata.ObjectiveChangedFor), func(d models.Duty) bool { return d == duty })
	metadata.SessionFrom = maps.Clone(metadata.SessionFrom)
	delete(metadata.SessionFrom, duty)
	return s.persistLocked(e)
}

func (s *service) checkRequested(ctx context.Context, e *execution, m *member, span *tracing.Span, turnID int64, model, version string, event agent.Event) {
	if observed, ok := agent.ObservedModel(event); ok {
		check := agent.CheckModel(model, observed)
		span.Event("model.effective", map[string]string{
			"requested_model": identifierOr(model, "default"), "effective_model": identifierOr(observed, "unknown"),
			"check": check, "binary_version": identifierOr(version, "unknown"), "evidence": "OBSERVED",
		})
		if check == agent.ModelMismatch {
			s.notice(ctx, e, "model-"+strconv.FormatInt(turnID, 10), fmt.Sprintf("%s ran %s but %s was requested", m.agent.Name, observed, model))
		}
	}
	if observed, ok := agent.ObservedEffort(event); ok {
		check := agent.CheckEffort(m.agent.Effort, observed)
		span.Event("effort.effective", map[string]string{
			"requested_effort": identifierOr(m.agent.Effort, "default"), "effective_effort": observed,
			"check": check, "evidence": "OBSERVED",
		})
		if check == agent.ModelMismatch {
			s.notice(ctx, e, "effort-"+strconv.FormatInt(turnID, 10), fmt.Sprintf("%s ran effort %s but %s was requested", m.agent.Name, observed, m.agent.Effort))
		}
	}
}

func observationsOf(observed []agent.Observation) []models.ExecutionObservation {
	out := make([]models.ExecutionObservation, 0, len(observed))
	for _, o := range observed {
		out = append(out, models.ExecutionObservation{
			Kind:           models.ObservationKind(strings.ToUpper(string(o.Kind))),
			Tool:           o.Tool,
			Command:        o.Command,
			CommandUnknown: o.CommandUnknown,
			Paths:          o.Paths,
			ExitCode:       o.ExitCode,
			Failed:         o.Failed,
			Succeeded:      o.Succeeded,
			Background:     o.Background,
			Output:         o.Output,
			Source:         o.Source,
			BatchCall:      o.BatchCall,
			BatchIndex:     o.BatchIndex,
			BatchSize:      o.BatchSize,
			DurationMillis: o.DurationMillis,
		})
	}
	return out
}

func observeLaunch(metrics *agent.ContextMetrics, event agent.Event, injectedDocuments int) {
	var launch struct {
		Resumed  bool `json:"resumed"`
		Injected int  `json:"injected"`
	}
	if event.Type != "context.launch" || json.Unmarshal(event.Raw, &launch) != nil {
		return
	}
	metrics.Resumed = launch.Resumed
	metrics.InjectedBootstrapBytes = launch.Injected
	if !launch.Resumed {
		metrics.InjectedDocuments = injectedDocuments
	}
}
