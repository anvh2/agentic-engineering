package workflow

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

const (
	maxChecks        = 20
	maxClaimedChecks = 5
	maxCheckBytes    = 160
)

var (
	shellWrapper = regexp.MustCompile(`^(?:\S*/)?(?:ba|z)?sh\s+-l?c\s+`)
	testInvoker  = regexp.MustCompile(`^(?:[A-Za-z_]\w*=\S*\s+)*(?:go\s+test|(?:npm|pnpm|yarn|bun)\s+(?:run\s+)?test\b|(?:npx\s+)?(?:vitest|jest)\b|pytest\b|python3?\s+-m\s+(?:pytest|unittest)\b|node\s+(?:--\S+\s+)*--test\b|cargo\s+test\b|make\s+(?:\S+\s+)*(?:test|check)\b|mvn\s+(?:\S+\s+)*(?:test|verify)\b|(?:\./)?gradlew?\s+(?:\S+\s+)*(?:test|check)\b|swift\s+test\b|dotnet\s+test\b|(?:bundle\s+exec\s+)?rspec\b|(?:\./)?(?:vendor/bin/)?phpunit\b)`)
	checkInvoker = regexp.MustCompile(`^(?:go\s+(?:vet|build)\b|golangci-lint\b|staticcheck\b|(?:npm|pnpm|yarn|bun)\s+(?:run\s+)?(?:build|lint|typecheck|type-check|check)\b|(?:npx\s+)?(?:tsc|eslint)\b|cargo\s+(?:build|check|clippy)\b|ruff\s+check\b|mypy\b|pyright\b|make\s+(?:\S+\s+)*(?:build|lint|vet)\b|(?:\./)?gradlew?\s+(?:\S+\s+)*(?:build|assemble)\b|swift\s+build\b|dotnet\s+build\b)`)
	// launcher is what may stand in front of a check without changing it.
	launcher = regexp.MustCompile(`^(?:(?:[A-Za-z_]\w*=\S*|env|time|nice|command|timeout\s+(?:-\S+\s+)*\S+)\s+)+`)
	// fileWriter matches a command that changes files outside an edit tool.
	fileWriter = regexp.MustCompile(`^(?:(?:sed|perl)\s+(?:\S+\s+)*-\S*i|(?:tee|mv|cp|rm|patch|touch|truncate|install|dd)\b|git\s+(?:-\S+\s+\S+\s+)*(?:apply|checkout|restore|reset|stash|merge|revert|am|cherry-pick|clean)\b|(?:gofmt|goimports|gofumpt)\s+(?:\S+\s+)*-w|(?:npx\s+)?prettier\s+(?:\S+\s+)*(?:--write|-w)\b|(?:npx\s+)?eslint\s+(?:\S+\s+)*--fix\b|(?:npm|pnpm|yarn|bun)\s+(?:install|i|ci|add|remove|update)\b|go\s+(?:get|generate|fmt|fix|mod\s+(?:tidy|edit))\b|cargo\s+(?:fmt|add|fix)\b|black\b|isort\b|ruff\s+(?:format|check\s+(?:\S+\s+)*--fix)\b)`)
	redirect   = regexp.MustCompile(`(?:^|[^-=<>&])>>?\s*([^\s&|;<>()]+)`)
	quoted     = regexp.MustCompile(`'[^']*'|"[^"]*"`)
	heredoc    = regexp.MustCompile(`<<-?\s*['"]?(\w+)['"]?`)
	// failureLine is how common runners report a failure in their own output.
	failureLine = regexp.MustCompile(`(?m)^\s*(?:--- FAIL|FAIL\b|FAILED\b|not ok\b|# fail [1-9]|Tests?:\s.*\b[1-9]\d* failed|=+ .*\b[1-9]\d* (?:failed|errors?)\b|test result: FAILED|error(?:\[\w+\])?:\s)`)
	codeSpan    = regexp.MustCompile("`([^`\\n]{3,200})`")
)

// segment is one simple command of a shell line and the operator that follows
// it ("" at the end).
type segment struct {
	text string
	next string
}

// segments splits a shell line at its operators and leaves quoted text whole.
func segments(command string) []segment {
	var (
		out     []segment
		current strings.Builder
		quote   byte
	)
	flush := func(operator string) {
		out = append(out, segment{text: strings.Trim(current.String(), " \t()"), next: operator})
		current.Reset()
	}
	for i := 0; i < len(command); i++ {
		c := command[i]
		switch {
		case c == '\\' && i+1 < len(command) && quote != '\'':
			current.WriteString(command[i : i+2])
			i++
		case quote != 0:
			if c == quote {
				quote = 0
			}
			current.WriteByte(c)
		case c == '\'' || c == '"':
			quote = c
			current.WriteByte(c)
		case strings.HasPrefix(command[i:], "&&"), strings.HasPrefix(command[i:], "||"):
			flush(command[i : i+2])
			i++
		case c == '|' || c == ';' || c == '\n':
			flush(string(c))
		default:
			current.WriteByte(c)
		}
	}
	flush("")
	return slices.DeleteFunc(out, func(s segment) bool { return s.text == "" && s.next != "" })
}

// plainCommand removes the shell a harness wraps a command in, and the text
// of a here-document, which is data and not commands.
func plainCommand(command string) string {
	command = strings.TrimSpace(command)
	if script := shellWrapper.ReplaceAllString(command, ""); script != command {
		script = strings.TrimSpace(script)
		if n := len(script); n >= 2 && (script[0] == '\'' || script[0] == '"') && script[n-1] == script[0] {
			script = script[1 : n-1]
		}
		command = script
	}
	for {
		start := heredoc.FindStringSubmatchIndex(command)
		if start == nil {
			return command
		}
		rest, ending := command[start[1]:], "\n"+command[start[2]:start[3]]
		line, _, _ := strings.Cut(rest, "\n")
		after := ""
		if end := strings.Index(rest, ending); end >= 0 {
			after = rest[end+len(ending):]
		}
		command = command[:start[0]] + line + after
	}
}

func isTestCommand(command string) bool {
	_, test, _ := checkOf(command)
	return test
}

func isCheckSegment(text string) (check, test bool) {
	text = launcher.ReplaceAllString(strings.TrimSpace(text), "")
	if testInvoker.MatchString(text) {
		return true, true
	}
	return checkInvoker.MatchString(text), false
}

// checkOf reports whether a command line runs a verification command, whether
// that is a test, and whether the line's exit code is that command's own. In
// `go test ./... | tail` it is not: the pipe succeeds when tail does.
func checkOf(command string) (check, test, decisive bool) {
	parts := segments(plainCommand(command))
	last, pipefail := -1, false
	for i, part := range parts {
		if strings.HasPrefix(part.text, "set ") && strings.Contains(part.text, "pipefail") {
			pipefail = true
		}
		isCheck, isTest := isCheckSegment(part.text)
		if isCheck {
			check, last = true, i
			test = test || isTest
		}
	}
	if !check {
		return false, false, false
	}
	decisive = last == 0 || parts[last-1].next != "||"
	for _, part := range parts[last:] {
		decisive = decisive && (part.next == "" || part.next == "&&" || part.next == "|" && pipefail)
	}
	return check, test, decisive
}

func writesFiles(command string) bool {
	return slices.ContainsFunc(segments(plainCommand(command)), func(part segment) bool {
		text := launcher.ReplaceAllString(part.text, "")
		return fileWriter.MatchString(text) || slices.ContainsFunc(redirect.FindAllStringSubmatch(quoted.ReplaceAllString(text, `"file"`), -1), func(match []string) bool {
			return !slices.ContainsFunc(scratch, func(dir string) bool { return strings.HasPrefix(match[1], dir) })
		})
	})
}

// scratch holds the places a redirect may write without touching the change.
var scratch = []string{"/dev/", "/tmp/", "/private/tmp/", "/var/folders/", "$TMPDIR"}

func checkResult(o models.ExecutionObservation, decisive bool) executionapi.CheckResult {
	if o.Kind == models.ObservationKindDenied {
		return executionapi.CheckResultRefused
	}
	if o.Background {
		return executionapi.CheckResultUnknown
	}
	if decisive && o.Failed || !decisive && failureLine.MatchString(o.Output) {
		return executionapi.CheckResultFailed
	}
	if decisive && o.Succeeded {
		return executionapi.CheckResultPassed
	}
	return executionapi.CheckResultUnknown
}

// verify reads what the checks of an execution did from the runtime's own
// record of its turns: the last run of every command, its result, and whether
// files changed after it. What an agent says about a check never enters it.
func verify(events []models.ExecutionEvent, turns []executionapi.Turn) executionapi.Verification {
	known, edited := make(map[int64]executionapi.Turn, len(turns)), map[int64]bool{}
	out := executionapi.Verification{Checks: []executionapi.Check{}}
	for _, turn := range turns {
		known[turn.ID] = turn
		incomplete := turn.Metadata.CommandTelemetry == agent.CommandTelemetryPartial || turn.Metadata.CommandTelemetry == agent.CommandTelemetryUnavailable
		out.Incomplete = out.Incomplete || incomplete
	}
	for _, event := range events {
		turn, ok := known[event.TurnID]
		if !ok {
			continue
		}
		for _, o := range event.Payload {
			if o.Kind == models.ObservationKindEdit && !o.Failed {
				out.Checks, edited[turn.ID] = outdate(out.Checks), true
				continue
			}
			if o.Command == "" || o.Kind != models.ObservationKindCommand && o.Kind != models.ObservationKindDenied {
				continue
			}
			check, test, decisive := checkOf(o.Command)
			if o.Kind == models.ObservationKindCommand && writesFiles(o.Command) {
				out.Checks, edited[turn.ID] = outdate(out.Checks), true
			}
			if !check {
				continue
			}
			command := strings.Join(strings.Fields(plainCommand(o.Command)), " ")
			out.Checks = slices.DeleteFunc(out.Checks, func(c executionapi.Check) bool { return c.Command == command })
			out.Checks = append(out.Checks, executionapi.Check{
				Command:  command,
				Result:   checkResult(o, decisive),
				ExitCode: o.ExitCode,
				// A command recovered from the harness's own session record
				// comes without its place among the turn's edits.
				Stale:  o.Source == agent.CommandSourceRollout && edited[turn.ID],
				Test:   test,
				Duty:   turn.Participant.Duty,
				TurnID: turn.ID,
			})
		}
	}
	out.Checks = out.Checks[max(len(out.Checks)-maxChecks, 0):]
	out.Tests = testState(out.Checks)
	return out
}

func outdate(checks []executionapi.Check) []executionapi.Check {
	for i := range checks {
		checks[i].Stale = true
	}
	return checks
}

// testState sums the tests up. The last run of any test command that failed
// decides, unless a later broad run of the same runner passed.
func testState(checks []executionapi.Check) executionapi.TestState {
	passed, unknown, stale := false, false, false
	for i, check := range checks {
		if !check.Test || check.Result == executionapi.CheckResultRefused {
			continue
		}
		if check.Result == executionapi.CheckResultFailed && !slices.ContainsFunc(checks[i+1:], func(later executionapi.Check) bool {
			return later.Test && later.Result == executionapi.CheckResultPassed && covers(later.Command, check.Command)
		}) {
			return executionapi.TestStateFailed
		}
		stale = stale || check.Stale
		passed = passed || !check.Stale && check.Result == executionapi.CheckResultPassed
		unknown = unknown || !check.Stale && check.Result == executionapi.CheckResultUnknown
	}
	switch {
	case passed:
		return executionapi.TestStatePassed
	case unknown:
		return executionapi.TestStateUnknown
	case stale:
		return executionapi.TestStateStale
	}
	return executionapi.TestStateMissing
}

// covers reports whether a passing test run includes what another one ran: it
// starts in the same folder with the same runner and names everything there.
func covers(passed, failed string) bool {
	place := func(command string) (dir, runner string, args []string) {
		for _, part := range segments(command) {
			text := launcher.ReplaceAllString(part.text, "")
			if rest, ok := strings.CutPrefix(text, "cd "); ok {
				dir = strings.TrimSpace(rest)
			}
			if match := testInvoker.FindString(text); match != "" {
				return dir, strings.Join(strings.Fields(match), " "), strings.Fields(text[len(match):])
			}
		}
		return dir, "", nil
	}
	dir, runner, args := place(passed)
	failedDir, failedRunner, _ := place(failed)
	if runner == "" || dir != failedDir || runner != failedRunner {
		return false
	}
	narrow := slices.ContainsFunc(args, func(arg string) bool {
		if strings.HasPrefix(arg, "-") {
			return strings.HasPrefix(arg, "-run") || strings.HasPrefix(arg, "-skip") || arg == "-k" || arg == "-t" || arg == "-short"
		}
		return arg != "./..." && arg != "run" && !strings.Contains(arg, ">")
	})
	return !narrow && (runner != "go test" || slices.Contains(args, "./..."))
}

// unobserved lists the checks a handoff names that the runtime never saw run.
func unobserved(handoff string, checks []executionapi.Check) []string {
	var out []string
	for _, match := range codeSpan.FindAllStringSubmatch(handoff, -1) {
		claimed := strings.Join(strings.Fields(plainCommand(match[1])), " ")
		if check, _, _ := checkOf(claimed); !check || slices.Contains(out, claimed) || len(out) == maxClaimedChecks {
			continue
		}
		if !slices.ContainsFunc(checks, func(c executionapi.Check) bool { return strings.Contains(c.Command, claimed) }) {
			out = append(out, claimed)
		}
	}
	return out
}

// history is what the runtime recorded of a piece of work, oldest first.
type history struct {
	events []models.ExecutionEvent
	turns  []executionapi.Turn
}

// history reads the records of the work in the current worktrees, which
// began in the oldest execution of the lineage.
func (s *service) history(ctx context.Context, lineage []models.Execution) (history, error) {
	var out history
	for _, row := range lineage {
		events, err := s.executionEvents(ctx, row.ID)
		if err != nil {
			return history{}, err
		}
		turns, err := s.store.Turns(ctx, row.ID, maxHistoryTurns)
		if err != nil {
			s.log.WithName("Workflow.history").Error(err, "Store.Turns", "execution_id", row.ID)
			return history{}, err
		}
		slices.Reverse(turns)
		out.events, out.turns = append(out.events, events...), append(out.turns, turns...)
	}
	return out, nil
}

// checks returns the observed checks, beside the ones that a submission
// names and the runtime did not observe.
func (h history) checks(submission string) executionapi.Verification {
	out := verify(h.events, h.turns)
	out.Unobserved = unobserved(submission, out.Checks)
	return out
}

func (h history) worked(duty models.Duty) bool {
	return slices.ContainsFunc(h.turns, func(turn executionapi.Turn) bool { return turn.Participant.Duty == duty })
}

// lastReport is the final response of the latest turn on a duty that has one.
func (h history) lastReport(duty models.Duty) string {
	for _, turn := range slices.Backward(h.turns) {
		if text := strings.TrimSpace(turn.FinalText); text != "" && turn.Participant.Duty == duty {
			return text
		}
	}
	return ""
}

func checkLine(c executionapi.Check) string {
	result := strings.ToLower(string(c.Result))
	if c.ExitCode != nil && c.Result == executionapi.CheckResultFailed {
		result = fmt.Sprintf("failed (exit %d)", *c.ExitCode)
	}
	switch {
	case c.Result == executionapi.CheckResultRefused:
		result = "refused by the harness, so it did not run"
	case c.Result == executionapi.CheckResultUnknown:
		result = "ran, result unknown (its own exit code was not observed)"
	case c.Stale:
		result += ", before later file changes (stale)"
	}
	by := "assignee"
	if c.Duty == models.DutyReviewer {
		by = "reviewer"
	}
	return "- " + quote(c.Command, maxCheckBytes) + ": " + result + " [" + by + "]"
}

// verificationText tells a reader what the runtime observed. It names a
// missing, stale or failed test as such, whatever the handoff says.
func verificationText(v executionapi.Verification) string {
	var b strings.Builder
	b.WriteString("\n\nChecks the runtime observed (its own record of the commands, not what an agent reported; the last run of each, oldest first):\n")
	for _, check := range v.Checks {
		b.WriteString(checkLine(check) + "\n")
	}
	switch v.Tests {
	case executionapi.TestStateFailed:
		b.WriteString("The last observed run of a test FAILED. A claim that the tests pass is unverified until you have run them yourself.\n")
	case executionapi.TestStateStale:
		b.WriteString("Files changed after the last observed test run, so no test result covers this change as it is now.\n")
	case executionapi.TestStateMissing:
		b.WriteString("No test run was observed for this change.\n")
	case executionapi.TestStateUnknown:
		b.WriteString("A test ran, but the runtime could not observe its result.\n")
	}
	if len(v.Unobserved) > 0 {
		b.WriteString("The handoff names checks that the runtime did not observe: " + quote(strings.Join(v.Unobserved, "; "), maxCheckBytes*maxClaimedChecks) + ".\n")
	}
	if v.Incomplete {
		b.WriteString("The harness's record of these sessions is incomplete, so a check that is missing here may still have run.\n")
	}
	return b.String()
}
