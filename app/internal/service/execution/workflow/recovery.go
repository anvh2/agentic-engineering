package workflow

import (
	"context"
	"math"
	"slices"
	"strconv"
	"time"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
)

const (
	recoveredKind     = "command.recovered"
	recoveredSequence = math.MaxInt32
)

func (s *service) recoverTurns(ctx context.Context, row models.Execution) {
	logger := s.log.WithName("Workflow.recoverTurns").WithValues("execution_id", row.ID)
	turns, err := s.store.Turns(ctx, row.ID, maxHistoryTurns)
	if err != nil {
		logger.Error(err, "Store.Turns")
		return
	}
	if !slices.ContainsFunc(turns, func(t executionapi.Turn) bool { return t.Status == models.TurnStatusInterrupted }) {
		return
	}
	events, err := s.executionEvents(ctx, row.ID)
	if err != nil {
		return
	}
	// A native session may have gone on in a later execution of the issue, and
	// a lost turn ends where the session's next turn began.
	later := turns
	if all, err := s.issueTurns(ctx, &execution{row: row}); err == nil {
		later = all
	}
	for _, turn := range turns {
		if turn.Status != models.TurnStatusInterrupted || turn.NativeSessionID == "" {
			continue
		}
		if turn.Participant.Harness == models.HarnessClaude {
			s.recoverClaudeUsage(ctx, turn, later)
			continue
		}
		s.recoverCodexTurn(ctx, row, turn, events)
	}
}

func (s *service) recoverClaudeUsage(ctx context.Context, turn executionapi.Turn, turns []executionapi.Turn) {
	if len(turn.Usage) > 0 {
		return
	}
	var next time.Time
	for _, other := range turns {
		if other.NativeSessionID == turn.NativeSessionID && other.CreatedAt.After(turn.CreatedAt) && (next.IsZero() || other.CreatedAt.Before(next)) {
			next = other.CreatedAt
		}
	}
	usage := agent.InterruptedClaudeUsage(agent.ClaudeHomes(), turn.NativeSessionID, turn.CreatedAt, next)
	if len(usage) == 0 {
		return
	}
	if err := s.runtime.RecordLostTurnUsage(ctx, turn.ID, usage); err != nil {
		s.log.WithName("Workflow.recoverClaudeUsage").Info("usage not recovered", "turn_id", turn.ID, "error", err.Error())
	}
}

func (s *service) recoverCodexTurn(ctx context.Context, row models.Execution, turn executionapi.Turn, events []models.ExecutionEvent) {
	logger := s.log.WithName("Workflow.recoverCodexTurn").WithValues("turn_id", turn.ID)
	var streamed []string
	for _, event := range events {
		if event.TurnID != turn.ID {
			continue
		}
		if event.Kind == recoveredKind {
			return
		}
		for _, o := range event.Payload {
			if o.Kind == models.ObservationKindCommand {
				streamed = append(streamed, o.Command)
			}
		}
	}
	result := agent.ReconcileInterruptedTurn(agent.CodexHomes(""), turn.NativeSessionID, turn.CreatedAt, streamed)
	if len(result.Missing) > 0 {
		observations := make([]agent.Observation, len(result.Missing))
		for i, command := range result.Missing {
			observations[i] = command.Observation()
		}
		recovered := models.ExecutionEvent{
			TurnID:     turn.ID,
			Sequence:   recoveredSequence,
			Kind:       recoveredKind,
			Payload:    observationsOf(observations),
			OccurredAt: time.Now().UTC(),
		}
		if err := s.store.WriteExecutionEvents(ctx, []models.ExecutionEvent{recovered}); err != nil {
			logger.Error(err, "Store.WriteExecutionEvents")
		}
	}
	if result.Usage != nil && len(turn.Usage) == 0 {
		if err := s.runtime.RecordLostTurnUsage(ctx, turn.ID, []agent.Usage{*result.Usage}); err != nil {
			logger.Info("usage not recovered", "error", err.Error())
		}
	}
	report := exemodels.TurnReport{CommandTelemetry: result.State, CommandTelemetryReason: result.Reason, CommandsReconciled: len(result.Missing)}
	note := commandTelemetryNote(turn.Participant.Username, report)
	if note == "" {
		return
	}
	e, err := s.load(ctx, row)
	if err != nil {
		return
	}
	s.notice(ctx, e, "telemetry-"+strconv.FormatInt(turn.ID, 10), note)
}
