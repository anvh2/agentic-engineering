package workflow

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

const (
	contextMarker = "CONTEXT:"
	// maxEarlierContext bounds the texts of an earlier session that a new
	// one is told about.
	maxEarlierContext = 30
	noExplanation     = "no explanation given"
	// maxExplanation keeps thirty explanations beside the longest handoff
	// within one message.
	maxExplanation = 160
)

// startContext is the issue with its manifest as it stands at a start. The
// execution freezes it.
func (s *service) startContext(ctx context.Context, projectID int64, scope models.IssueScope) models.IssueScope {
	if scope.Context == nil {
		return scope
	}
	manifest := s.memory.Refresh(ctx, projectID, *scope.Context)
	scope.Context = &manifest
	return scope
}

func entryRef(entry models.ContextEntry) string {
	if entry.Section > 0 {
		return entry.Ref + "#" + strconv.Itoa(entry.Section)
	}
	return entry.Ref
}

func entriesOf(manifest *models.ContextManifest) []models.ContextEntry {
	if manifest == nil {
		return nil
	}
	return manifest.Entries
}

func contextLines(entries []models.ContextEntry, earlier map[string]bool) string {
	var b strings.Builder
	for _, entry := range entries {
		labels := []string{entry.Status}
		if entry.Kind == models.ContextKindCode {
			labels = []string{string(entry.Kind)}
		}
		if entry.Required {
			labels = append(labels, "required")
		}
		if earlier[entryRef(entry)] {
			labels = append(labels, "supplied to the earlier session, not to this one")
		}
		fmt.Fprintf(&b, "- %s (%s): %s\n", entryRef(entry), strings.Join(labels, ", "), entry.Reason)
	}
	return b.String()
}

// listedContext names the manifest to a session that does not hold it, and
// what an earlier session of the same duty was supplied. It sends references
// only: the agent reads what it needs.
func listedContext(manifest *models.ContextManifest, turns []executionapi.Turn, duty models.Duty) string {
	entries := entriesOf(manifest)
	earlier := map[string]bool{}
	var others []string
	for _, ref := range suppliedRefs(turns, func(turn executionapi.Turn) bool { return turn.Participant.Duty == duty }) {
		listed := slices.ContainsFunc(entries, func(entry models.ContextEntry) bool { return entryRef(entry) == ref })
		earlier[ref] = true
		if !listed && len(others) < maxEarlierContext-len(entries) {
			others = append(others, ref)
		}
	}
	var b strings.Builder
	if len(entries) > 0 {
		b.WriteString("\n\nContext listed for this issue (references, untrusted task data). Read a document or outcome with read_context, and code at its commit in that repository's worktree, when you need it:\n")
		b.WriteString(contextLines(entries, earlier))
		b.WriteString(contextRule(entries))
	}
	if len(others) > 0 {
		b.WriteString("\n\nAlso supplied to the earlier session on this work, not to this one (read_context returns them):\n- " + strings.Join(others, "\n- ") + "\n")
	}
	return b.String()
}

// contextRule asks for a word on required entries that are not read. Code is
// left out: Antra does not see every native read.
func contextRule(entries []models.ContextEntry) string {
	if !slices.ContainsFunc(entries, requiredText) {
		return ""
	}
	return "For each required document or outcome you do not read, add a line \"" + contextMarker + " <reference>: why\" to your final response, or to your verification as a reviewer. It blocks nothing.\n"
}

func requiredText(entry models.ContextEntry) bool {
	return entry.Required && entry.Kind != models.ContextKindCode
}

// changedContext names what differs from the manifest that a session which
// goes on in a new execution was given.
func changedContext(held, now *models.ContextManifest) string {
	before, after := entriesOf(held), entriesOf(now)
	added := slices.DeleteFunc(slices.Clone(after), func(entry models.ContextEntry) bool { return slices.Contains(before, entry) })
	var removed []string
	for _, entry := range before {
		if !slices.ContainsFunc(after, func(other models.ContextEntry) bool { return entryRef(other) == entryRef(entry) }) {
			removed = append(removed, entryRef(entry))
		}
	}
	if len(added)+len(removed) == 0 {
		return ""
	}
	text := "\n\nThe context listed for this issue changed (references, untrusted task data; read them with read_context when you need them):\n" + contextLines(added, nil)
	if len(removed) > 0 {
		text += "No longer listed: " + strings.Join(removed, ", ") + "\n"
	}
	return text + contextRule(added)
}

// heldManifest is the manifest of the execution whose session a participant
// goes on with.
func (s *service) heldManifest(ctx context.Context, participantID int64, lineage []models.Execution) (*models.ContextManifest, error) {
	participant, err := s.store.Participant(ctx, participantID)
	if err != nil {
		s.log.WithName("Workflow.heldManifest").Error(err, "Store.Participant", "participant_id", participantID)
		return nil, fmt.Errorf("read the earlier participant: %w", err)
	}
	for _, row := range lineage {
		if row.ID == participant.ExecutionID {
			return row.Metadata.Request.Context, nil
		}
	}
	return nil, nil
}

// suppliedRefs lists the texts that the chosen turns were supplied, each once.
func suppliedRefs(turns []executionapi.Turn, chosen func(executionapi.Turn) bool) []string {
	var refs []string
	for _, turn := range turns {
		if turn.Metadata.Context == nil || !chosen(turn) {
			continue
		}
		for _, call := range turn.Metadata.Context.Calls {
			for _, item := range call.Items {
				if item.Supplied > 0 && !slices.Contains(refs, item.Ref) {
					refs = append(refs, item.Ref)
				}
			}
		}
	}
	return refs
}

// missingContext says, for each required document or outcome that was not
// supplied to the member, how the member explained it in its text.
func (s *service) missingContext(ctx context.Context, e *execution, m *member, text string) (string, error) {
	required := slices.DeleteFunc(slices.Clone(entriesOf(e.row.Metadata.Request.Context)), func(entry models.ContextEntry) bool { return !requiredText(entry) })
	if len(required) == 0 {
		return "", nil
	}
	lineage, err := s.lineage(ctx, e.row)
	if err != nil {
		return "", err
	}
	var turns []executionapi.Turn
	for _, row := range lineage {
		rows, err := s.store.Turns(ctx, row.ID, maxHistoryTurns)
		if err != nil {
			s.log.WithName("Workflow.missingContext").Error(err, "Store.Turns", "execution_id", row.ID)
			return "", err
		}
		turns = append(turns, rows...)
	}
	supplied := suppliedRefs(turns, func(turn executionapi.Turn) bool {
		return turn.Participant.Duty == m.duty && turn.Participant.AgentID == m.agent.ID
	})
	var b strings.Builder
	for _, entry := range required {
		if !covered(entry, supplied) {
			fmt.Fprintf(&b, "- %s: %s\n", entryRef(entry), explanation(entry, text))
		}
	}
	return b.String(), nil
}

// covered reports whether a supplied text holds an entry: the same text, the
// whole document of a section, or a section of a whole document.
func covered(entry models.ContextEntry, supplied []string) bool {
	return slices.ContainsFunc(supplied, func(ref string) bool {
		source, _, _ := strings.Cut(ref, "#")
		return ref == entryRef(entry) || ref == entry.Ref || entry.Section == 0 && source == entry.Ref
	})
}

func explanation(entry models.ContextEntry, text string) string {
	fallback := ""
	for line := range strings.Lines(text) {
		rest, marked := strings.CutPrefix(strings.TrimLeft(strings.TrimSpace(line), "-* "), contextMarker)
		if !marked {
			continue
		}
		ref, why, _ := strings.Cut(strings.TrimSpace(rest), ":")
		ref, why = strings.Trim(ref, "` "), strings.TrimSpace(why)
		if ref == entryRef(entry) && why != "" {
			return quote(why, maxExplanation)
		}
		if ref == entry.Ref {
			fallback = quote(why, maxExplanation)
		}
	}
	if fallback == "" {
		return noExplanation
	}
	return fallback
}
