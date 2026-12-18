package workflow

import (
	"context"
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

var (
	criticalChange = regexp.MustCompile(`(?i)(^|[^a-z])(auth[a-z]*|sql|migrations?|schema|secrets?|permissions?|billing|payments?|sandbox|credentials?|crypto|security|terraform|iam|payroll|destructive|drop table|delete from)([^a-z]|$)|\.github/workflows/|\.tf$`)
	dependencyFile = regexp.MustCompile(`(?i)(^|/)(go\.(sum|mod|work)|package(-lock)?\.json|yarn\.lock|pnpm-lock\.yaml|cargo\.(toml|lock)|requirements.*\.txt|pyproject\.toml|gemfile(\.lock)?|dockerfile)$`)
)

func reviewScope(meta models.ExecutionMetadata) string {
	critical := criticalChange.MatchString(meta.Request.Title + "\n" + meta.Request.Description)
	docs, dependencies, incomplete, files := true, false, false, 0
	for _, repo := range meta.Repositories {
		incomplete = incomplete || repo.SnapshotCommit == "" || repo.PatchTruncated || len(repo.Files) != 0 && repo.PatchChecksum == ""
		for _, f := range repo.Files {
			files++
			path := strings.ToLower(f.Path)
			docs = docs && (strings.HasSuffix(path, ".md") || strings.HasSuffix(path, ".txt"))
			critical = critical || criticalChange.MatchString(path)
			dependencies = dependencies || dependencyFile.MatchString(path)
		}
	}
	switch {
	case critical:
		return "Critical risk. Check authorization, data integrity, failure and rollback paths. Require fresh applicable evidence and report residual risk."
	case incomplete || files == 0:
		return "Scope uncertain. Inspect the full snapshot, identify missing evidence and verify before approval."
	case dependencies || len(meta.Repositories) > 1:
		return "Dependencies or multiple repositories involved. Recheck affected consumers and integration. Prior test results can be stale."
	case docs:
		return "Documentation scope. Check examples, links and consistency. Escalate if the diff changes behavior."
	default:
		return "Standard scope. Check affected behavior, failure cases and regressions."
	}
}

func (s *service) verificationContext(ctx context.Context, e *execution) string {
	s.mu.Lock()
	meta := cloneMetadata(e.row.Metadata)
	id, attempt := e.row.ID, e.attempt.Number
	s.mu.Unlock()
	note := "\n\n" + reviewScope(meta)
	turns, err := s.store.Turns(ctx, id, maxHistoryTurns)
	if err != nil {
		return note
	}
	var developer int64
	for _, turn := range turns {
		if turn.AttemptNumber == attempt && turn.Participant.Duty == models.DutyAssignee && turn.ID > developer {
			developer = turn.ID
		}
	}
	if developer == 0 {
		return note
	}
	events, err := s.executionEvents(ctx, id)
	if err != nil {
		return note
	}
	var observations strings.Builder
	count := 0
	for _, command := range commandsOf(events, turns) {
		if command.TurnID != developer || !command.Test || command.Background || count >= 6 {
			continue
		}
		result := "unknown"
		if command.Failed {
			result = "failed"
		} else if command.ExitCode != nil {
			result = fmt.Sprintf("exit %d", *command.ExitCode)
		}
		digest := sha256.Sum256([]byte(command.Command))
		fmt.Fprintf(&observations, " %x=%s", digest[:6], result)
		count++
	}
	if count == 0 {
		return note + " No foreground developer test was observed for this handoff. Verify independently."
	}
	return note + fmt.Sprintf(" Developer turn %d, observed test command hashes and outcomes:%s. These precede capture and cannot establish snapshot validity. Check the handoff and rerun missing, stale or risky checks.", developer, observations.String())
}
