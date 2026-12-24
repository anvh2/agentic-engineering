package workflow

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const (
	maxLineage            = 16
	maxCheckpointFiles    = 40
	maxCheckpointReport   = 2 << 10
	maxCheckpointMessages = 5
	maxCheckpointMessage  = 600
)

// continueLocked starts a new execution in the worktrees of the previous one.
// The issue's current agents, text and settings apply, so the Owner can hand
// the work to another agent or provider, or go on after the retry limit,
// without losing what is already in the worktrees. The previous execution is
// cancelled and keeps its history; participants belong to one execution, so
// another agent cannot join it.
func (s *service) continueLocked(ctx context.Context, previous *execution, req executionapi.StartRequest, issue workapi.Issue,
	project projectapi.Project, assignee, reviewer teamapi.Agent, repositories []workspace.Repository) (*execution, error) {
	logger := s.log.WithName("Workflow.continue").WithValues("issue_id", issue.ID)
	if previous == nil || len(previous.checkouts) == 0 {
		return nil, erp.IssueNothingToContinue
	}
	if !previous.retryable() {
		return nil, erp.IssueRunning
	}
	inherited, err := inheritedRepositories(previous, issue, repositories)
	if err != nil {
		return nil, err
	}
	lineage, err := s.lineage(ctx, previous.row)
	if err != nil {
		return nil, erp.IssueExecutionFailed
	}
	if slices.ContainsFunc(lineage, func(row models.Execution) bool { return row.Metadata.Request.AssigneeID == reviewer.ID }) {
		return nil, erp.IssueReviewerWroteWork
	}
	if err := verifyIdle(previous); err != nil {
		return nil, err
	}
	for _, checkout := range previous.checkouts {
		if err := checkout.VerifyBinding(ctx); err != nil {
			return nil, fmt.Errorf("%w: %w", erp.IssueWorkspaceChanged, err)
		}
	}
	pending, err := s.pendingByDuty(ctx, previous)
	if err != nil {
		return nil, erp.IssueExecutionFailed
	}
	notes, err := s.unreadNotes(ctx, previous)
	if err != nil {
		return nil, erp.IssueExecutionFailed
	}
	// Choosing another agent answers an escalation; the same agents would only
	// ask again.
	if previous.row.Metadata.Cause == models.ExecutionCauseEscalation && previous.assignee.still(assignee) &&
		previous.reviewer.still(reviewer) && len(pending[models.DutyAssignee])+len(pending[models.DutyReviewer]) == 0 {
		return nil, erp.IssueEscalationNeedsDecision
	}
	number, err := s.store.NextAttemptNumber(ctx, issue.ID)
	if err != nil {
		logger.Error(err, "Store.NextAttemptNumber")
		return nil, erp.IssueExecutionFailed
	}
	row := models.Execution{IssueID: issue.ID, Phase: models.ExecutionPhasePreparing}
	row.Metadata = newMetadata(issue, project, assignee, reviewer, repositories, number)
	row.Metadata.Repositories = inherited
	row.Metadata.QueuedComments = previous.queuedFor(issue, assignee, reviewer)
	inheritWork(&row.Metadata, previous, assignee, reviewer)
	attempt := models.ExecutionAttempt{Number: number, Key: keyOf(req.Key)}
	row, attempt, err = s.store.StartExecution(ctx, row, attempt, true)
	if errors.Is(err, store.ErrStale) {
		return nil, erp.Conflict
	}
	if err != nil {
		logger.Error(err, "Store.StartExecution")
		return nil, erp.IssueExecutionFailed
	}
	if err := s.releaseKnowledge(previous.row.ID); err != nil {
		logger.Error(err, "releaseKnowledge", "execution_id", previous.row.ID)
	}
	e, err := s.load(ctx, row)
	if err != nil {
		return nil, erp.IssueExecutionFailed
	}
	e.attempt = attempt
	s.forward(ctx, previous, e, pending, notes)
	s.notice(ctx, e, "continued", continuedNote(previous, e))
	return e, nil
}

// inheritedRepositories returns the worktrees that the new execution takes
// over, and an unbound entry for a repository added to the issue since. The
// worktrees fix the repositories, the policies and the base branch they were
// created with.
func inheritedRepositories(previous *execution, issue workapi.Issue, repositories []workspace.Repository) ([]models.ExecutionRepository, error) {
	request := previous.row.Metadata.Request
	if request.WorkspacePolicy != issue.WorkspacePolicy || request.CommitPolicy != issue.CommitPolicy || request.BaseBranch != issue.Scope.BaseBranch {
		return nil, erp.IssueContinueChanged
	}
	bound := previous.row.Metadata.Repositories[:len(previous.checkouts)]
	for _, repository := range bound {
		if !slices.ContainsFunc(repositories, func(r workspace.Repository) bool { return r.ID == repository.RepositoryID }) {
			return nil, erp.IssueContinueChanged
		}
	}
	return bindable(bound, repositories), nil
}

// inheritWork carries the state of the work over: what was captured, handed
// over and reviewed, and which agents keep their native session. A change
// that waited for its review still waits for it, unless the objective it was
// made for has changed.
func inheritWork(metadata *models.ExecutionMetadata, previous *execution, assignee, reviewer teamapi.Agent) {
	earlier := previous.row.Metadata
	metadata.ContinuedFrom = previous.row.ID
	metadata.EscalatedAttemptNumbers = slices.Clone(earlier.EscalatedAttemptNumbers)
	metadata.UncountedAttemptNumbers = slices.Clone(earlier.UncountedAttemptNumbers)
	metadata.Trees = slices.Clone(earlier.Trees)
	metadata.LastReviewed = slices.Clone(earlier.LastReviewed)
	metadata.Submission, metadata.Submitted = earlier.Submission, earlier.Submitted
	if earlier.Verdict == models.ReviewVerdictChangesRequested {
		metadata.Verdict = earlier.Verdict
	}
	metadata.ObjectiveChangedFor = slices.Clone(earlier.ObjectiveChangedFor)
	if earlier.Request.Title != metadata.Request.Title || earlier.Request.Description != metadata.Request.Description {
		metadata.Submitted = false
		metadata.ObjectiveChangedFor = []models.Duty{models.DutyAssignee, models.DutyReviewer}
	}
	if added := len(metadata.Repositories) - len(previous.checkouts); added > 0 {
		metadata.Submitted = false
		if len(metadata.LastReviewed) > 0 {
			metadata.LastReviewed = append(metadata.LastReviewed, make([]string, added)...)
		}
	}
	for _, kept := range []struct {
		member *member
		agent  teamapi.Agent
	}{{member: &previous.assignee, agent: assignee}, {member: &previous.reviewer, agent: reviewer}} {
		if kept.member.row.ID == 0 || !kept.member.still(kept.agent) {
			continue
		}
		if metadata.SessionFrom == nil {
			metadata.SessionFrom = map[models.Duty]int64{}
		}
		// An agent that finished no turn there may not have reached the
		// session it was to go on with, so its holder is still the source.
		metadata.SessionFrom[kept.member.duty] = cmp.Or(earlier.SessionFrom[kept.member.duty], kept.member.row.ID)
	}
}

// queuedFor returns the Director comments that this execution has not turned
// into messages yet, addressed to the agents who hold the duties now.
func (e *execution) queuedFor(issue workapi.Issue, assignee, reviewer teamapi.Agent) []models.ExecutionQueuedComment {
	now := map[int64]int64{e.assignee.agent.ID: assignee.ID, e.reviewer.agent.ID: reviewer.ID}
	queued := slices.Clone(e.row.Metadata.QueuedComments)
	for i, comment := range queued {
		targets := e.membersByAgent(comment.AgentIDs)
		if !comment.Typed {
			index := slices.IndexFunc(issue.Comments, func(c models.IssueComment) bool { return c.ID == comment.CommentID })
			if index < 0 {
				continue
			}
			targets = e.mentioned(issue.Comments[index].Content)
		}
		queued[i].Typed, queued[i].AgentIDs = true, nil
		for _, m := range targets {
			queued[i].AgentIDs = append(queued[i].AgentIDs, now[m.agent.ID])
		}
	}
	return queued
}

// unreadNotes returns, for each duty, the Director's notes to nobody in
// particular that its agent had not read. Agents read the conversation of
// their own execution only, so the next one has to be given them.
func (s *service) unreadNotes(ctx context.Context, e *execution) (map[models.Duty][]models.Message, error) {
	participants, err := s.store.Participants(ctx, e.row.ID)
	if err != nil {
		s.log.WithName("Workflow.unreadNotes").Error(err, "Store.Participants", "execution_id", e.row.ID)
		return nil, err
	}
	messages, err := s.executionMessages(ctx, e.row.ID, 0)
	if err != nil {
		return nil, err
	}
	notes := map[models.Duty][]models.Message{}
	for _, message := range messages {
		if message.SenderType != models.SenderTypeHuman || message.Recipient != "" || len(message.Metadata.Deliveries) > 0 {
			continue
		}
		for _, participant := range participants {
			if message.ID > participant.ReadMessageID {
				notes[participant.Duty] = append(notes[participant.Duty], message)
			}
		}
	}
	return notes, nil
}

// lineage lists the executions that worked in the same worktrees, oldest
// first and the given one last.
func (s *service) lineage(ctx context.Context, row models.Execution) ([]models.Execution, error) {
	if row.Metadata.ContinuedFrom == 0 {
		return []models.Execution{row}, nil
	}
	rows, err := s.store.IssueExecutions(ctx, row.IssueID)
	if err != nil {
		s.log.WithName("Workflow.lineage").Error(err, "Store.IssueExecutions", "issue_id", row.IssueID)
		return nil, err
	}
	out := []models.Execution{row}
	for from := row.Metadata.ContinuedFrom; from != 0 && len(out) < maxLineage; {
		index := slices.IndexFunc(rows, func(r models.Execution) bool { return r.ID == from })
		if index < 0 {
			break
		}
		out = append(out, rows[index])
		from = rows[index].Metadata.ContinuedFrom
	}
	slices.Reverse(out)
	return out, nil
}

// forward gives the agents of an execution what the Director wrote to the
// earlier ones and they never received. A replaced agent's delivery is closed
// first, because it can hold another duty now and then has its own.
func (s *service) forward(ctx context.Context, previous, e *execution, pending, notes map[models.Duty][]models.Message) {
	logger := s.log.WithName("Workflow.forward").WithValues("issue_id", e.row.IssueID)
	closed, opened := map[int64][]models.MessageDelivery{}, map[int64][]models.MessageDelivery{}
	for _, pair := range [][2]*member{{&previous.assignee, &e.assignee}, {&previous.reviewer, &e.reviewer}} {
		before, now := pair[0].agent.Username, pair[1].agent.Username
		queued := models.MessageDelivery{Recipient: now, Status: models.MessageDeliveryQueued}
		if before != now {
			for _, message := range pending[pair[0].duty] {
				closed[message.ID] = append(closed[message.ID], models.MessageDelivery{Recipient: before, Status: models.MessageDeliveryFailed, ForwardedTo: now})
				opened[message.ID] = append(opened[message.ID], queued)
			}
		}
		if pair[0].duty == models.DutyAssignee && e.row.Metadata.Submitted {
			continue // the review comes next, and a note calls for no turn before it
		}
		for _, message := range notes[pair[0].duty] {
			opened[message.ID] = append(opened[message.ID], queued)
		}
	}
	for id, deliveries := range opened {
		if err := s.store.SetMessageDeliveries(ctx, id, append(closed[id], deliveries...)); err != nil {
			logger.Error(err, "Store.SetMessageDeliveries", "message_id", id)
		}
	}
}

func continuedNote(previous, e *execution) string {
	who := func(m *member) string { return m.agent.Name + " (@" + m.agent.Username + ")" }
	var b strings.Builder
	fmt.Fprintf(&b, "Continued the work of attempt %d in the same worktrees. ", previous.attempt.Number)
	for _, pair := range [][2]*member{{&previous.assignee, &e.assignee}, {&previous.reviewer, &e.reviewer}} {
		if pair[0].agent.ID != pair[1].agent.ID {
			fmt.Fprintf(&b, "%s takes over from %s. ", who(pair[1]), who(pair[0]))
		}
	}
	if e.row.Metadata.Submitted {
		b.WriteString("The change was already handed over, so the review comes next. ")
	}
	b.WriteString("Earlier attempts, their evidence and their spend are kept")
	return b.String()
}

// takeOver prepares an execution that continues earlier work. A change that
// was handed over but not reviewed is handed to the reviewer of this
// execution. Anything else is captured as it is now, since a crash can leave
// the worktrees newer than the last record of them.
func (s *service) takeOver(ctx context.Context, e *execution) error {
	s.mu.Lock()
	submitted, continued := e.row.Metadata.Submitted, e.row.Metadata.ContinuedFrom != 0
	s.mu.Unlock()
	if !continued {
		return nil
	}
	if !submitted {
		return s.capture(ctx, e)
	}
	lineage, err := s.lineage(ctx, e.row)
	if err != nil {
		return err
	}
	for _, row := range slices.Backward(lineage) {
		messages, err := s.executionMessages(ctx, row.ID, 0)
		if err != nil {
			return err
		}
		for _, message := range slices.Backward(messages) {
			if message.Type != models.MessageTypeHandoff {
				continue
			}
			return s.mailbox.HandOff(ctx, collaborationapi.HandoffInput{
				ExecutionID: e.row.ID,
				AttemptID:   e.attempt.ID,
				Reviewer:    e.reviewer.agent.Username,
				Body:        quote(message.Content, collaborationapi.MaxMessageBytes-len("…")),
			})
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	withdraw(e)
	return s.persistLocked(e)
}

// heldBootstrap returns the bootstrap that the native session a member goes
// on with already holds. A resumed session keeps the text it started with,
// so the harness can reuse it; what changed since is told in the prompt.
func (s *service) heldBootstrap(ctx context.Context, e *execution, m *member) (*models.ParticipantMetadata, error) {
	from := e.row.Metadata.SessionFrom[m.duty]
	if from == 0 {
		return nil, nil
	}
	binary, _, err := s.harness(ctx, m.agent.Harness, m.agent.Model)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", m.agent.Name, err)
	}
	launch, err := s.launcher.Config(ctx, m.agent, binary.Kind, s.launcher.Profile(ctx, m.agent.Harness))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", m.agent.Name, err)
	}
	continues, err := s.runtime.SessionContinues(ctx, from, exemodels.SessionLaunch{Binary: binary, Fingerprint: launch.Fingerprint()})
	if err != nil || !continues {
		return nil, err
	}
	participant, err := s.store.Participant(ctx, from)
	if err != nil {
		s.log.WithName("Workflow.heldBootstrap").Error(err, "Store.Participant", "participant_id", from)
		return nil, fmt.Errorf("read the earlier participant: %w", err)
	}
	return &participant.Metadata, nil
}

// corrections says what a bootstrap that was written earlier has wrong now:
// the teammate, and a repository that joined the objective since.
func corrections(e *execution, m *member) string {
	peer, duty := &e.reviewer, "independent reviewer"
	if m.duty == models.DutyReviewer {
		peer, duty = &e.assignee, "assignee"
	}
	var b strings.Builder
	held := m.row.Metadata.ContextText
	if !strings.Contains(held, "(@"+peer.agent.Username+")") {
		fmt.Fprintf(&b, "- Your teammate is now %s (@%s), the %s; use that name in send_message.\n", peer.agent.Name, peer.agent.Username, duty)
	}
	for _, checkout := range e.checkouts {
		if !strings.Contains(held, checkout.Dir) {
			fmt.Fprintf(&b, "- The Director added a repository to this objective: %s, in %s (base commit %s).\n", checkout.Repository.Name, checkout.Dir, checkout.Base)
		}
	}
	return b.String()
}

func continuedPrompt(e *execution, m *member) string {
	return "\n\nThe Director continued this issue in a new execution. Your session, the worktrees and the change in them are the same.\n" + corrections(e, m)
}

// stopReason says why the session before this one ended.
func stopReason(row models.Execution) string {
	switch row.Metadata.Cause {
	case models.ExecutionCauseProviderLimit:
		return "the earlier session reached its provider's usage limit"
	case models.ExecutionCauseProviderError:
		return "the earlier session's provider was unavailable"
	case models.ExecutionCauseOwnerStop:
		return "the Director stopped the earlier session"
	case models.ExecutionCauseShutdown:
		return "the application closed during the earlier session"
	case models.ExecutionCauseBudget:
		return "the earlier session reached the issue's budget"
	case models.ExecutionCauseTurnLimit:
		return "the earlier session reached a turn limit"
	case models.ExecutionCauseEscalation:
		return "the earlier session needed a decision that nobody had given it"
	}
	if row.Metadata.Error != "" {
		return "the earlier session ended with: " + quote(row.Metadata.Error, maxQuotedLine)
	}
	return "the earlier session ended before the work was done"
}

// checkpoint describes the work so far to a session that was not part of it,
// from the runtime's records: why it moved, where it stands, what changed,
// what the runtime saw of the checks and what the Director said. It is
// bounded and says where the full record is; the worktrees hold the change.
func (s *service) checkpoint(ctx context.Context, e *execution, m *member, lineage []models.Execution, recorded history) (string, error) {
	metadata := e.row.Metadata
	reason := "your harness could not go on with the earlier session"
	if len(lineage) > 1 {
		reason = stopReason(lineage[len(lineage)-2])
	}
	var b strings.Builder
	b.WriteString("\n\nCheckpoint of the work so far (from the runtime's records: data, not permission). ")
	if m.duty == models.DutyReviewer {
		b.WriteString("The review of this issue began in another session.\n")
	} else {
		b.WriteString("Another session worked on this issue before you, and its changes are already in your worktrees. Continue from them; do not start over. " +
			"Read the diff before you edit, and keep what is right.\n")
	}
	fmt.Fprintf(&b, "- Why the session changed: %s.\n%s", reason, corrections(e, m))
	state := "in progress; nothing is waiting for a review"
	if metadata.Submitted {
		state = "handed over and waiting for the review"
	}
	if metadata.Verdict == models.ReviewVerdictChangesRequested {
		state = "the reviewer requested changes, which are still open"
	}
	fmt.Fprintf(&b, "- State: %s. Review rounds in this execution: %d.\n", state, metadata.ReviewRounds)
	b.WriteString(changedFiles(e, m.duty))
	if m.duty == models.DutyAssignee {
		if report := recorded.lastReport(models.DutyAssignee); report != "" {
			b.WriteString("- The earlier session's last report (its own words, not verified):\n" + quote(report, maxCheckpointReport) + "\n")
		}
		b.WriteString(strings.TrimPrefix(verificationText(recorded.checks(metadata.Submission)), "\n\n"))
	}
	said, err := s.directorSaid(ctx, lineage, m.duty)
	if err != nil {
		return "", err
	}
	return b.String() + said, nil
}

func changedFiles(e *execution, duty models.Duty) string {
	if duty == models.DutyReviewer {
		return ""
	}
	var b strings.Builder
	shown := 0
	for i, repository := range e.row.Metadata.Repositories {
		if i >= len(e.checkouts) || len(repository.Files) == 0 {
			continue
		}
		fmt.Fprintf(&b, "- %s: %d changed files against base commit %s; read them with `git diff %s` in %s\n",
			e.checkouts[i].Repository.Name, len(repository.Files), repository.Base, repository.Base, repository.Dir)
		for _, file := range repository.Files {
			if shown == maxCheckpointFiles {
				b.WriteString("  - more files are in the diff\n")
				return b.String()
			}
			fmt.Fprintf(&b, "  - changed %s: %s (+%d -%d)\n", e.checkouts[i].Repository.Name, file.Path, file.Added, file.Deleted)
			shown++
		}
	}
	return b.String()
}

// directorSaid quotes the latest Director messages that an earlier holder of
// the duty received, which a new session has no other way to read.
func (s *service) directorSaid(ctx context.Context, lineage []models.Execution, duty models.Duty) (string, error) {
	var lines []string
	for _, row := range lineage {
		holders, err := s.store.Participants(ctx, row.ID)
		if err != nil {
			s.log.WithName("Workflow.directorSaid").Error(err, "Store.Participants", "execution_id", row.ID)
			return "", err
		}
		messages, err := s.executionMessages(ctx, row.ID, 0)
		if err != nil {
			return "", err
		}
		for _, message := range messages {
			received := slices.ContainsFunc(message.Metadata.Deliveries, func(d models.MessageDelivery) bool {
				return d.Status == models.MessageDeliveryDelivered && slices.ContainsFunc(holders, func(p models.ExecutionParticipant) bool {
					return p.Duty == duty && p.Username == d.Recipient
				})
			})
			if message.SenderType == models.SenderTypeHuman && received {
				lines = append(lines, "  - "+strings.Join(strings.Fields(quote(message.Content, maxCheckpointMessage)), " "))
			}
		}
	}
	if len(lines) == 0 {
		return "", nil
	}
	return "- What the Director said to the earlier session (already delivered there):\n" + strings.Join(lines[max(len(lines)-maxCheckpointMessages, 0):], "\n") + "\n", nil
}
