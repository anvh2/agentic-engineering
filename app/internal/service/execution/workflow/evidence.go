package workflow

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
)

const maxActivityCommandBytes = 200

var (
	shellWrapper = regexp.MustCompile(`^(?:\S*/)?(?:ba|z)?sh\s+-l?c\s+`)
	testInvoker  = regexp.MustCompile(`^(?:[A-Za-z_]\w*=\S*\s+)*(?:go\s+test|(?:npm|pnpm|yarn|bun)\s+(?:run\s+)?test\b|(?:npx\s+)?(?:vitest|jest)\b|pytest\b|python3?\s+-m\s+(?:pytest|unittest)\b|node\s+(?:--\S+\s+)*--test\b|cargo\s+test\b|make\s+(?:\S+\s+)*(?:test|check)\b|mvn\s+(?:\S+\s+)*(?:test|verify)\b|(?:\./)?gradlew?\s+(?:\S+\s+)*(?:test|check)\b|swift\s+test\b|dotnet\s+test\b|(?:bundle\s+exec\s+)?rspec\b|(?:\./)?(?:vendor/bin/)?phpunit\b)`)
)

// isTestCommand reports whether any simple command in the line starts a known
// test runner. It is a label for the Director, not proof that tests passed.
func isTestCommand(command string) bool {
	command = shellWrapper.ReplaceAllString(strings.TrimSpace(command), "")
	command = strings.Trim(command, `"'`)
	separators := strings.NewReplacer("&&", "\n", "||", "\n", ";", "\n", "|", "\n")
	for _, part := range strings.Split(separators.Replace(command), "\n") {
		if testInvoker.MatchString(strings.TrimLeft(part, " \t(")) {
			return true
		}
	}
	return false
}

// describe renders an observed native action for the activity log.
func describe(o agent.Observation) string {
	if o.Kind == agent.ObservedText {
		return o.Output
	}
	command := o.Command
	if len(command) > maxActivityCommandBytes {
		command = strings.ToValidUTF8(command[:maxActivityCommandBytes], "") + "…"
	}
	if o.Kind == agent.ObservedCommand {
		outcome := "SUCCEEDED"
		if o.Background {
			outcome = "started in background; result not observed"
		} else if o.ExitCode != nil {
			outcome = fmt.Sprintf("exit %d", *o.ExitCode)
		} else if o.Failed {
			outcome = "FAILED"
		}
		if o.Source == agent.CommandSourceRollout {
			// Say where the record came from: the stream did not report it.
			outcome += ", recovered from the Codex session record"
		}
		return fmt.Sprintf("ran `%s` (%s)", command, outcome)
	}
	if o.Kind == agent.ObservedEdit {
		verb := "edited"
		if o.Failed {
			verb = "failed to edit"
		}
		return verb + " " + strings.Join(o.Paths, ", ")
	}
	if o.Kind == agent.ObservedCollaboration {
		if o.Failed {
			return "MCP " + o.Tool + " returned an error"
		}
		return "called MCP " + o.Tool
	}
	target := command
	if target == "" {
		target = o.Tool
	}
	return fmt.Sprintf("native permission or hook refused `%s`", target)
}

func writePatch(path, patch string) (resultErr error) {
	file, err := os.CreateTemp(filepath.Dir(path), "patch-*")
	if err != nil {
		return err
	}
	defer func() {
		if resultErr == nil {
			return
		}
		cleanup := os.Remove(file.Name())
		if !errors.Is(cleanup, os.ErrNotExist) {
			resultErr = errors.Join(resultErr, cleanup)
		}
	}()
	_, err = file.WriteString(patch)
	if err = errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func (s *Service) restorePatchPreview(repository *workflowapi.RepositoryState) {
	path := repository.PatchPath
	if repository.Patch != "" || path == "" || filepath.Dir(path) != s.evidenceDir {
		return
	}
	content, err := os.ReadFile(path)
	if err != nil {
		s.log.Error(err, "restore persisted patch", "repository", repository.ID)
		return
	}
	if fmt.Sprintf("%x", sha256.Sum256(content)) != repository.PatchSHA256 {
		s.log.Error(erp.IssueStale, "persisted patch digest mismatch", "repository", repository.ID)
		return
	}
	if len(content) > maxPatchPreview {
		content = content[:maxPatchPreview]
		repository.PatchTruncated = true
	}
	repository.Patch = strings.ToValidUTF8(string(content), "")
}

// commandTelemetryNote tells the reader when a turn's command evidence is not
// simply the native stream: commands were recovered, or could not be ruled out.
// A complete stream needs no note.
func commandTelemetryNote(agentName string, report runtimeapi.TurnReport) string {
	switch report.CommandTelemetry {
	case agent.CommandTelemetryReconciled:
		return fmt.Sprintf("%s's native stream omitted %d command(s) that ran inside batched calls; they were recovered from the Codex session record", agentName, report.CommandsReconciled)
	case agent.CommandTelemetryPartial:
		return fmt.Sprintf("%s's command evidence is partial: %s", agentName, report.CommandTelemetryReason)
	case agent.CommandTelemetryUnavailable:
		return fmt.Sprintf("%s's command evidence could not be checked against the Codex session record (%s); commands inside batched calls cannot be ruled out", agentName, report.CommandTelemetryReason)
	}
	return ""
}
