package recovery_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"

	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

const transcriptModel = "claude-haiku-5-5"

// transcriptRequest is one usage line of a Claude Code session transcript.
func transcriptRequest(t *testing.T, at time.Time, session, id, model string, input, read, write, output int64) string {
	t.Helper()
	line, err := json.Marshal(map[string]any{
		"type": "assistant", "sessionId": session, "isSidechain": false, "timestamp": at.UTC().Format(time.RFC3339Nano),
		"message": map[string]any{"id": id, "model": model, "usage": map[string]any{
			"input_tokens": input, "cache_read_input_tokens": read, "cache_creation_input_tokens": write, "output_tokens": output,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(line) + "\n"
}

// lostRequests are the three requests of the lost turn. Claude repeats a
// request once per content block; only its last counters are the request's.
func lostRequests(t *testing.T, at time.Time, session string) string {
	t.Helper()
	return transcriptRequest(t, at, session, "msg_1", transcriptModel, 3, 0, 35000, 2) +
		transcriptRequest(t, at, session, "msg_1", transcriptModel, 3, 0, 35000, 410) +
		transcriptRequest(t, at, session, "msg_2", transcriptModel, 5, 35000, 1800, 620) +
		transcriptRequest(t, at, session, "msg_3", transcriptModel, 7, 36800, 2322, 1) +
		transcriptRequest(t, at, session, "msg_3", transcriptModel, 7, 36800, 2322, 800)
}

func writeTranscript(t *testing.T, home, project, session, content string) {
	t.Helper()
	dir := filepath.Join(home, "projects", project)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, session+".jsonl"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// recoveredClaudeRun kills the application in a Claude turn, lets write leave
// the transcripts, and starts the application again.
func recoveredClaudeRun(t *testing.T, write func(home, session string, now time.Time)) (workflowapi.Execution, *execfixture.Fixture) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	seed, point := crashApplication(t, teammodel.HarnessClaude)
	write(home, point.Session, time.Now())
	options, _ := crashAppOptions(teammodel.HarnessClaude)
	f := execfixture.Open(t, seed, options)
	view := f.View(t)
	if view.Phase != workflowapi.PhaseInterrupted || len(view.Runs) != 1 {
		t.Fatalf("recovered %s with %d runs", view.Phase, len(view.Runs))
	}
	return view, f
}

// The tokens of a Claude turn the application lost come from Claude Code's own
// transcript: each request once, only this turn's, as a lower bound.
func TestRestartRecoversTheUsageOfALostClaudeTurn(t *testing.T) {
	view, f := recoveredClaudeRun(t, func(home, session string, now time.Time) {
		writeTranscript(t, home, "-work", session,
			transcriptRequest(t, now.Add(-time.Hour), session, "msg_0", transcriptModel, 9, 9000, 900, 99)+ // an earlier turn
				lostRequests(t, now, session)+
				transcriptRequest(t, now, "another-session", "msg_x", transcriptModel, 9, 9000, 900, 99)+
				transcriptRequest(t, now, session, "msg_s", "<synthetic>", 0, 0, 0, 0)+
				`{"type":"assistant","sessionId":"`) // cut off by the crash
	})
	turn := view.Runs[0].TurnID
	check := func() {
		t.Helper()
		lost := turnUsage(t, f, view.ObjectiveID, turn)
		if len(lost) != 1 || lost[0].Model != transcriptModel || lost[0].Coverage != observability.UsageCoveragePartial || lost[0].CostUSD != nil {
			t.Fatalf("lost turn usage = %+v, want one PARTIAL row without a cost", lost)
		}
		if input := got(lost[0].UncachedInput) + got(lost[0].CacheRead) + got(lost[0].CacheWrite); input != 110937 || got(lost[0].Output) != 1830 || got(lost[0].PeakContext) != 39129 {
			t.Fatalf("lost turn = %d in, %d out, peak %d; want 110937, 1830, 39129", input, got(lost[0].Output), got(lost[0].PeakContext))
		}
	}
	check()
	f.Restart(t)
	check()

	// The recovered row does not stand in the way of a retry.
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "after\n"}))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, execfixture.Passed(""), nil))
	f.Start(t)
	f.Wait(t, workflowapi.PhaseInReview)
	check()
}

// A transcript that cannot be tied to the turn proves nothing: its usage stays
// unknown, never zero, and the application still starts.
func TestLostClaudeTurnWithoutAReadableTranscriptStaysUnknown(t *testing.T) {
	for name, write := range map[string]func(home, session string, now time.Time){
		"missing": func(string, string, time.Time) {},
		"only earlier turns": func(home, session string, now time.Time) {
			writeTranscript(t, home, "-work", session, lostRequests(t, now.Add(-time.Hour), session))
		},
		"another session": func(home, session string, now time.Time) {
			writeTranscript(t, home, "-work", session, lostRequests(t, now, "another-session"))
		},
		"ambiguous": func(home, session string, now time.Time) {
			writeTranscript(t, home, "-work", session, lostRequests(t, now, session))
			writeTranscript(t, home, "-other", session, lostRequests(t, now, session))
		},
		"malformed": func(home, session string, _ time.Time) {
			writeTranscript(t, home, "-work", session, strings.Repeat("not json\n", 3))
		},
		"unknown shape": func(home, session string, now time.Time) {
			writeTranscript(t, home, "-work", session, strings.ReplaceAll(lostRequests(t, now, session), "output_tokens", "completion_tokens"))
		},
		"unreadable": func(home, session string, _ time.Time) {
			if err := os.MkdirAll(filepath.Join(home, "projects", "-work", session+".jsonl"), 0o700); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			view, f := recoveredClaudeRun(t, write)
			if usage := turnUsage(t, f, view.ObjectiveID, view.Runs[0].TurnID); len(usage) != 0 {
				t.Fatalf("usage = %+v, want none", usage)
			}
		})
	}
}
