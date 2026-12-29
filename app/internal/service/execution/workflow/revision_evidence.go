package workflow

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

const (
	checkTreeTimeout  = time.Second
	checkSampleBudget = 3 * time.Second
	maxCheckSamples   = 8
)

type checkSampler struct {
	pending map[string]checkStartSample
	spent   time.Duration
	samples int
}

func newCheckSampler() *checkSampler {
	return &checkSampler{pending: map[string]checkStartSample{}}
}

// sampleCheckTree records the tracked Git tree without touching HEAD or the
// user's index. Samples bracket observed native events, not the actual process;
// they do not attest ignored files, toolchain, working directory or environment.
func (s *service) sampleCheckTree(ctx context.Context, e *execution, sampler *checkSampler) []string {
	if len(e.checkouts) != 1 || sampler.samples >= maxCheckSamples || sampler.spent >= checkSampleBudget {
		return nil
	}
	start := time.Now()
	sampler.samples++
	defer func() { sampler.spent += time.Since(start) }()
	ctx, cancel := context.WithTimeout(ctx, min(checkTreeTimeout, checkSampleBudget-sampler.spent))
	defer cancel()
	tree, err := e.checkouts[0].Tree(ctx)
	if err != nil || tree == "" {
		return nil
	}
	return []string{tree}
}

type checkStartSample struct {
	command string
	trees   []string
}

// captureCheckStart keeps a bounded set of observed starts for one native turn.
// Ambiguous parallel tool-use blocks, missing IDs and rollout-only records
// cannot produce a matching pair.
func (s *service) captureCheckStart(ctx context.Context, e *execution, sampler *checkSampler, event agent.Event, running int) {
	if running > 1 {
		clear(sampler.pending)
		return
	}
	id, command, ok := agent.CommandStart(event)
	if !ok || running != 1 {
		return
	}
	if _, exists := sampler.pending[id]; exists {
		return
	}
	clear(sampler.pending)
	if !candidateCommand(command) {
		return
	}
	if trees := s.sampleCheckTree(ctx, e, sampler); len(trees) != 0 {
		sampler.pending[id] = checkStartSample{command: command, trees: trees}
	}
}

// captureCheckResult attaches samples only for a correlated successful
// foreground command. Missing starts never silently become positive evidence.
func (s *service) captureCheckResult(ctx context.Context, e *execution, sampler *checkSampler, observations []agent.Observation, payload []models.ExecutionObservation, running int) {
	for i, o := range observations {
		switch o.Kind {
		case agent.ObservedCommand, agent.ObservedDenied, agent.ObservedEdit, agent.ObservedCollaboration:
		default:
			continue
		}
		start, exists := sampler.pending[o.CommandID]
		clear(sampler.pending)
		if !exists || running != 0 || len(payload) != 1 || o.Command != start.command || !candidateObservation(payload[i]) {
			continue
		}
		payload[i].CheckStartTrees = start.trees
		payload[i].CheckTrees = s.sampleCheckTree(ctx, e, sampler)
	}
}

func candidateObservation(o models.ExecutionObservation) bool {
	if o.Kind != models.ObservationKindCommand || !o.Succeeded || o.Failed || o.Background ||
		o.CommandUnknown || o.Source == agent.CommandSourceRollout || o.ExitCode != nil && *o.ExitCode != 0 {
		return false
	}
	return candidateCommand(o.Command)
}

func candidateCommand(command string) bool {
	// Reject raw redirections before plainCommand can strip a heredoc. Do
	// not associate checks whose displayed/normalized command loses spaces.
	if strings.ContainsAny(command, "<>\r\n") {
		return false
	}
	plain := plainCommand(command)
	if strings.Join(strings.Fields(plain), " ") != plain {
		return false
	}
	check, _, decisive := checkOf(command)
	if !check || !decisive || writesFiles(command) || len(command) > maxCheckBytes {
		return false
	}
	// Do not treat a pipeline, compound shell program, or a command with a
	// substituted argument as an exact check identity.
	parts := segments(plainCommand(command))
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
				if candidateObservation(o) && slices.Equal(o.CheckStartTrees, trees) && slices.Equal(o.CheckTrees, trees) {
					line := fmt.Sprintf("- check %d (turn %d): observed pass, matching start and result event trees", i+1, check.TurnID)
					if cached := observedGoCacheHits(o); cached > 0 {
						line += fmt.Sprintf("; %d native Go package cache-hit lines observed (not a fresh run of those packages)", cached)
					}
					lines = append(lines, line)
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
		"\nThese are runtime observations, not a certified cache hit. The event-time samples are not synchronous process attestations; working directory, ignored files, toolchain and external environment are not certified. " +
		"Independently establish equivalence before relying on a candidate; otherwise run the required check. Report any reuse with its original turn and revision, never as your own run."
}

// A native Go test result cache hit is reported per package. Count only
// the retained runner output lines, not the packages inferred from the command
// or a model's summary. Output may be partial or JSON, so this is a lower bound.
var goCachedPackageLine = regexp.MustCompile(`(?m)^ok[ \t]+\S+[ \t]+\(cached\)[ \t]*\r?$`)

func observedGoCacheHits(o models.ExecutionObservation) int {
	if !candidateObservation(o) {
		return 0
	}
	parts := segments(plainCommand(o.Command))
	last := launcher.ReplaceAllString(parts[len(parts)-1].text, "")
	if last != "go test" && !strings.HasPrefix(last, "go test ") {
		return 0
	}
	return len(goCachedPackageLine.FindAllStringIndex(o.Output, -1))
}

// verificationActivity counts command observations, not cache hits or proven
// duplicate execution. The same command text can run in distinct environments.
func verificationActivity(h history) string {
	duties := make(map[int64]models.Duty, len(h.turns))
	for _, turn := range h.turns {
		duties[turn.ID] = turn.Participant.Duty
	}
	assignee, reviewer, repeated, timed := 0, 0, 0, 0
	var assigneeMillis, reviewerMillis int64
	cachedPackages := 0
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
			if o.DurationMillis != nil && *o.DurationMillis >= 0 {
				timed++
				if duty == models.DutyAssignee {
					assigneeMillis += *o.DurationMillis
				} else {
					reviewerMillis += *o.DurationMillis
				}
			}
			cachedPackages += observedGoCacheHits(o)
			key := strings.TrimSpace(o.Command)
			if seen[key] {
				repeated++
			}
			seen[key] = true
		}
	}
	return fmt.Sprintf("Verification command observations (retained work-lineage events): assignee %d, reviewer %d, repeated command text %d (not proven duplicate results). "+
		"Observed check event latency sum: assignee %d ms, reviewer %d ms, timed %d of %d (overlap possible; not critical-path time). "+
		"Observed Go package cache-hit output lines: %d (retained output only, not Antra evidence reuse). ",
		assignee, reviewer, repeated, assigneeMillis, reviewerMillis, timed, assignee+reviewer, cachedPackages)
}
