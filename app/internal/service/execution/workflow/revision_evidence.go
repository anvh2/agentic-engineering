package workflow

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

const checkTreeTimeout = 3 * time.Second

// sampleCheckTrees records a bounded, best-effort sample after a native check
// returns. This uses the same Git tree mechanism as the handoff, without
// modifying HEAD or the user's index. A sample cannot prove what was present
// at command start or in ignored files, external services or the shell's
// environment. It is therefore advisory and does not authorize skipping a gate.
func (s *service) sampleCheckTrees(ctx context.Context, e *execution, payload []models.ExecutionObservation) {
	if len(e.checkouts) != 1 || len(payload) != 1 || !candidateObservation(payload[0]) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, checkTreeTimeout)
	defer cancel()
	tree, err := e.checkouts[0].Tree(ctx)
	if err != nil || tree == "" {
		return
	}
	payload[0].CheckTrees = []string{tree}
}

func candidateObservation(o models.ExecutionObservation) bool {
	if o.Kind != models.ObservationKindCommand || !o.Succeeded || o.Failed || o.Background ||
		o.CommandUnknown || o.Source == agent.CommandSourceRollout || o.ExitCode != nil && *o.ExitCode != 0 {
		return false
	}
	check, _, decisive := checkOf(o.Command)
	if !check || !decisive || writesFiles(o.Command) || len(o.Command) > maxCheckBytes {
		return false
	}
	// Do not treat a pipeline, compound shell program, or a command with a
	// substituted argument as an exact check identity.
	parts := segments(plainCommand(o.Command))
	if len(parts) != 1 && !(len(parts) == 2 && strings.HasPrefix(parts[0].text, "cd ") && parts[0].next == "&&") {
		return false
	}
	for _, part := range parts {
		if strings.ContainsAny(part.text, "$`<>|;&\n") {
			return false
		}
	}
	return true
}

// reviewEvidenceCandidates associates observations with the content under
// review. Older observations, partial telemetry, and mismatched trees never
// become candidates. The reviewer still independently establishes applicability
// and reruns missing or uncertain checks. There is no automatic result cache.
func reviewEvidenceCandidates(h history, v executionapi.Verification, trees []string, repositories []models.ExecutionRepository) string {
	if v.Incomplete || len(trees) != 1 || len(repositories) != 1 || trees[0] == "" || repositories[0].SnapshotCommit == "" {
		return ""
	}
	var lines []string
	for i, check := range v.Checks {
		if check.Stale || check.Result != executionapi.CheckResultPassed || check.Duty != models.DutyAssignee {
			continue
		}
		for _, event := range slices.Backward(h.events) {
			if event.TurnID != check.TurnID {
				continue
			}
			found := false
			for _, o := range slices.Backward(event.Payload) {
				if strings.Join(strings.Fields(plainCommand(o.Command)), " ") != check.Command {
					continue
				}
				found = true
				if candidateObservation(o) && slices.Equal(o.CheckTrees, trees) {
					lines = append(lines, fmt.Sprintf("- check %d (turn %d): observed pass, matching completion tree", i+1, check.TurnID))
				}
				break
			}
			if found {
				break
			}
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "\n\nVerification candidates for reviewed snapshot " + repositories[0].SnapshotCommit +
		" (tracked tree " + trees[0] + "; check numbers refer to the observed checks in order above):\n" + strings.Join(lines, "\n") +
		"\nThese are runtime observations, not a certified cache hit. The command-start tree, working directory, ignored files, toolchain and external environment are not certified by this sample. " +
		"Independently establish equivalence before relying on a candidate; otherwise run the required check. Report any reuse with its original turn and revision, never as your own run."
}

// verificationActivity counts command observations, not cache hits or proven
// duplicate execution. The same command text can run in distinct environments.
func verificationActivity(h history) string {
	duties := make(map[int64]models.Duty, len(h.turns))
	for _, turn := range h.turns {
		duties[turn.ID] = turn.Participant.Duty
	}
	assignee, reviewer, repeated := 0, 0, 0
	seen := make(map[string]bool)
	for _, event := range h.events {
		duty := duties[event.TurnID]
		if duty != models.DutyAssignee && duty != models.DutyReviewer {
			continue
		}
		for _, o := range event.Payload {
			if o.Kind != models.ObservationKindCommand || o.CommandUnknown || o.Background {
				continue
			}
			if check, _, _ := checkOf(o.Command); !check {
				continue
			}
			if duty == models.DutyAssignee {
				assignee++
			} else {
				reviewer++
			}
			key := strings.TrimSpace(o.Command)
			if seen[key] {
				repeated++
			}
			seen[key] = true
		}
	}
	return fmt.Sprintf("Verification command observations (work lineage): assignee %d, reviewer %d, repeated command text %d (not proven duplicate results). ", assignee, reviewer, repeated)
}
