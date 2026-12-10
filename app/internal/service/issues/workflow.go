package issues

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models/coordination"
	"github.com/anvh2/agentic-engineering/app/internal/models/observability"
	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/tracing"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const (
	maxPatchPreview = 200 << 10
	captureTimeout  = 3 * time.Minute

	purposeImplement = "implement"
	purposeRevise    = "revise"
	purposeHandoff   = "complete handoff"
	purposeReview    = "review"
	purposeVerdict   = "complete verdict"
	purposeVerify    = "complete verification"
	purposeRespond   = "respond to Director"
)

// step is what the worker must do next.
type step int

const (
	stepImplement step = iota
	stepAnswerAssignee
	stepReview
	stepStopped
	stepDone
)

// execute drives an issue until its change is approved. The order is fixed:
// the assignee submits and hands off, the reviewer judges that exact
// snapshot, and requested changes return to the assignee.
func (s *Service) execute(ctx context.Context, e *execution) (resultErr error) {
	s.mu.Lock()
	prepared := e.prepared
	s.mu.Unlock()
	if !prepared {
		span, parent := s.startStep(e, "PREPARATION", "execution.prepare", nil)
		err := s.prepare(ctx, e)
		s.endStep(e, span, parent, err)
		if err != nil {
			return err
		}
	}
	leases, err := s.acquireLeases(ctx, e)
	if err != nil {
		return err
	}
	// Idle persistent processes inherit these leases and outlive this run, so
	// the execution keeps them for its next run; work closes them when the
	// execution's processes are released.
	defer s.retainLeases(e, leases)
	e.leases = leases
	defer func() { e.leases = nil }()
	if e.request.WorkspacePolicy == working.Current && len(e.view.Runs) == e.priorRuns {
		for _, checkout := range e.assignee.checkouts {
			if err := checkout.VerifyClean(ctx); err != nil {
				return fmt.Errorf("%w: %w", erp.IssueWorkspaceDirty, err)
			}
		}
	}
	if err := s.deliverQueued(ctx, e); err != nil {
		return err
	}
	s.mu.Lock()
	if e.restartRounds {
		e.restartRounds = false
		e.view.ReviewRounds = 0
	}
	s.mu.Unlock()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		next, err := s.next(e)
		if err != nil {
			return err
		}
		if next == stepDone {
			return nil
		}
		if next == stepStopped {
			return context.Canceled
		}
		kind, name := "IMPLEMENTATION", "implementation"
		switch {
		case next == stepAnswerAssignee:
			kind, name = "RESPONSE", "director.response"
		case next == stepReview:
			kind, name = "REVIEW", "review"
		case e.view.ReviewRounds > 0:
			kind, name = "REVISION", "revision"
		}
		span, parent := s.startStep(e, kind, name, map[string]string{"round": strconv.Itoa(e.view.ReviewRounds)})
		if next == stepImplement {
			err = s.implement(ctx, e)
		} else if next == stepAnswerAssignee {
			err = s.answer(ctx, e)
		} else {
			err = s.review(ctx, e)
		}
		s.endStep(e, span, parent, err)
		if err != nil {
			return err
		}
	}
}

// next decides the next step. Completion is published under the same lock that
// reads the pending comments, so a comment can never be lost between them.
func (s *Service) next(e *execution) (step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.view.Phase == PhaseStopping {
		return stepStopped, nil
	}
	if !e.submitted {
		return stepImplement, nil
	}
	if len(e.pending[core.DutyAssignee]) > 0 {
		return stepAnswerAssignee, nil
	}
	if e.verdict != core.VerdictApproved || len(e.pending[core.DutyReviewer]) > 0 {
		return stepReview, nil
	}
	e.transition(PhaseInReview, "Waiting for the Director")
	s.recordLocked(e, "lifecycle", "Runtime", "Implementation and independent review complete; waiting for the Director")
	if err := s.persistLocked(e); err != nil {
		return stepDone, err
	}
	return stepDone, nil
}

// prepare verifies both agents can run, creates their worktrees for every
// linked repository and records the objective.
func (s *Service) prepare(ctx context.Context, e *execution) error {
	logger := s.log.WithName("Service.prepare").WithValues("issue_id", e.request.IssueID)
	members := []*participant{&e.assignee, &e.reviewer}
	dirs := make([]string, 0, len(e.request.Repositories))
	for _, r := range e.request.Repositories {
		dirs = append(dirs, r.Path)
	}

	if err := s.progress(e, PhasePreparing, "Verifying native harness logins"); err != nil {
		return err
	}
	dispatch, dispatchParent := s.startStep(e, "DISPATCH", "agent.dispatch", nil)
	for _, p := range members {
		_, resolvedModel, err := s.harness(ctx, p.profile.Harness, p.profile.Model)
		if err != nil {
			logger.Error(err, "Harness", "harness", p.profile.Harness)
			s.recordModelRejection(e, p, err)
			s.endStep(e, dispatch, dispatchParent, err)
			return fmt.Errorf("%s: %w", p.profile.Name, err)
		}
		s.mu.Lock()
		p.model = resolvedModel
		s.mu.Unlock()
	}
	s.endStep(e, dispatch, dispatchParent, nil)
	if err := s.progress(e, PhasePreparing, "Loading engineering knowledge"); err != nil {
		return err
	}
	snapshots := make(map[core.Duty]ExecutionContextPreview, len(members))
	build, buildParent := s.startStep(e, "CONTEXT", "context.build", nil)
	for _, p := range members {
		knowledge, err := s.knowledge(ctx, p.profile, dirs)
		if err != nil {
			logger.Error(err, "Knowledge", "agent_id", p.profile.ID)
			s.endStep(e, build, buildParent, err)
			return fmt.Errorf("%w: %s: %w", erp.KnowledgeFailed, p.profile.Name, err)
		}
		if knowledge.Release != nil {
			if err := knowledge.Release(); err != nil {
				s.log.WithName("Service.prepare").Error(err, "Knowledge.Release", "agent_id", p.profile.ID)
				s.endStep(e, build, buildParent, err)
				return fmt.Errorf("release knowledge for %s: %w", p.profile.Name, err)
			}
		}
		if s.contextBuilder != nil {
			knowledgeDir, err := s.knowledgeSessionDir(e, p.duty)
			if err != nil {
				s.endStep(e, build, buildParent, err)
				return err
			}
			snap, err := s.contextBuilder.BuildExecutionContext(ctx, ExecutionContextSource{
				Profile:            p.profile,
				Project:            e.projectSnapshot,
				RepositoryDirs:     dirs,
				Task:               e.request.Title + " " + e.request.Description + " " + e.request.AcceptanceCriteria,
				Phase:              initialPurpose(p),
				KnowledgeDirectory: knowledgeDir,
			})
			if err != nil {
				logger.Error(err, "BuildExecutionContext", "agent_id", p.profile.ID)
				s.endStep(e, build, buildParent, err)
				return fmt.Errorf("%s: build execution context: %w", p.profile.Name, err)
			}
			snapshots[p.duty] = snap
			s.traceAgentContext(e, build, p, snap)
		}
	}
	s.mu.Lock()
	e.contextSnapshots = snapshots
	s.mu.Unlock()
	s.endStep(e, build, buildParent, nil)

	if err := s.progress(e, PhasePreparing, "Binding execution worktrees"); err != nil {
		return err
	}
	bind, bindParent := s.startStep(e, "WORKSPACE", "workspace.bind", map[string]string{"repository_count": strconv.Itoa(len(e.request.Repositories))})
	bound := [2]int{len(e.assignee.checkouts), len(e.reviewer.checkouts)}
	err := s.createWorktrees(ctx, e)
	s.endStep(e, bind, bindParent, err)
	if err != nil {
		return err
	}
	preflight, preflightParent := s.startStep(e, "PREFLIGHT", "environment.preflight", nil)
	err = s.preflightTools(ctx, e)
	s.endStep(e, preflight, preflightParent, err)
	if err != nil {
		s.discardUnusedWorktrees(ctx, e, bound)
		return err
	}

	projectID := e.request.ProjectID
	if e.projectSnapshot == nil {
		project, err := s.store.CreateProject(ctx, projectName(e.request), "Working issue execution")
		if err != nil {
			return fmt.Errorf("create execution project: %w", err)
		}
		projectID = project.ID
	}
	input := core.ObjectiveInput{
		ProjectID:          projectID,
		Title:              e.request.Title,
		Description:        e.request.Description,
		AcceptanceCriteria: e.request.AcceptanceCriteria,
		Tasks: []core.TaskInput{{
			Title:       e.request.Title,
			Description: "Implement the issue and hand it off for independent review.",
		}},
		// The service is the only driver: automatic wakes would race it.
		WakeBudget: 0,
	}
	for _, p := range members {
		input.Participants = append(input.Participants, core.ParticipantInput{
			Agent:         strings.ToUpper(p.profile.Harness),
			AgentID:       p.profile.ID,
			Name:          p.profile.Name,
			Username:      p.profile.Username,
			Role:          p.profile.Role,
			Duty:          p.duty,
			Model:         p.model,
			KnowledgeRoot: p.profile.KnowledgeRoot,
			Languages:     p.profile.Languages,
			Assigned:      p.profile.Assigned,
			Workdir:       p.checkouts[0].Dir,
		})
	}
	objective, err := s.store.CreateObjective(ctx, input)
	if err != nil {
		return fmt.Errorf("create execution objective: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range members {
		p.id = objective.Participants[p.profile.Username]
	}
	e.view.ObjectiveID, e.prepared = objective.ID, true
	s.recordLocked(e, "lifecycle", "Runtime", fmt.Sprintf("Prepared worktrees for %d repositories", len(e.request.Repositories)))
	return s.persistLocked(e)
}

// discardUnusedWorktrees removes the worktrees this preparation created when it
// fails before any agent ran, so a failed environment check leaves nothing
// behind and a retry starts from the repository. Worktrees from earlier
// attempts, the Director's current checkout, and any worktree git reports as
// holding changes are kept: removal is refused for those, and the refusal is
// only logged. bound is how many checkouts each participant already held.
func (s *Service) discardUnusedWorktrees(ctx context.Context, e *execution, bound [2]int) {
	logger := s.log.WithName("Service.discardUnusedWorktrees").WithValues("issue_id", e.request.IssueID)
	// The caller's context may be the reason preparation failed.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	s.worktreeMu.Lock()
	defer s.worktreeMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := 0
	for i, p := range []*participant{&e.assignee, &e.reviewer} {
		for len(p.checkouts) > bound[i] {
			last := p.checkouts[len(p.checkouts)-1]
			if last.Dir == last.Repository.Path {
				break // the Director's own checkout is never removed
			}
			if err := workspace.Discard(ctx, last); err != nil {
				logger.Error(err, "workspace.Discard", "repository", last.Repository.Name)
				s.recordLocked(e, "lifecycle", "Runtime", "Kept the "+string(p.duty)+" worktree of "+last.Repository.Name+" because it could not be removed safely")
				break
			}
			p.checkouts = p.checkouts[:len(p.checkouts)-1]
			removed++
			index := len(p.checkouts)
			if index < len(e.view.Repositories) {
				state := &e.view.Repositories[index]
				if p.duty == core.DutyAssignee {
					state.AssigneeDir, state.BaseCommit = "", ""
				} else {
					state.ReviewerDir = ""
				}
			}
		}
	}
	if removed > 0 {
		s.recordLocked(e, "lifecycle", "Runtime", fmt.Sprintf("Removed %d unused worktrees created by the failed preflight", removed))
	}
}

var labelPattern = regexp.MustCompile(`[^a-z0-9]+`)

func (s *Service) createWorktrees(ctx context.Context, e *execution) error {
	logger := s.log.WithName("Service.createWorktrees").WithValues("issue_id", e.request.IssueID)
	s.worktreeMu.Lock()
	defer s.worktreeMu.Unlock()
	label := strings.Trim(labelPattern.ReplaceAllString(strings.ToLower(e.request.IssueKey), "-"), "-")
	if label == "" || len(label) > 24 {
		label = "issue"
	}
	for _, p := range []*participant{&e.assignee, &e.reviewer} {
		for i, repository := range e.request.Repositories {
			if i < len(p.checkouts) {
				if err := p.checkouts[i].VerifyBinding(ctx); err != nil {
					return fmt.Errorf("%w: %w", erp.IssueWorkspaceChanged, err)
				}
				continue
			}
			name := "ae-" + label + "-" + strings.ToLower(string(p.duty))
			var (
				checkout workspace.Checkout
				err      error
			)
			if p.duty == core.DutyReviewer {
				checkout, err = workspace.CreateAt(ctx, repository, name, e.assignee.checkouts[i].Base)
			} else if e.request.WorkspacePolicy == working.Current {
				checkout, err = workspace.BindCurrent(ctx, repository)
				if errors.Is(err, workspace.ErrDirty) {
					err = fmt.Errorf("%w: %w", erp.IssueWorkspaceDirty, err)
				}
			} else {
				checkout, err = workspace.Create(ctx, repository, name)
			}
			if err != nil {
				logger.Error(err, "workspace.Create", "repository", repository.Name)
				return err
			}
			s.mu.Lock()
			p.checkouts = append(p.checkouts, checkout)
			state := &e.view.Repositories[i]
			if p.duty == core.DutyAssignee {
				state.BaseCommit, state.AssigneeDir = checkout.Base, checkout.Dir
			} else {
				state.ReviewerDir = checkout.Dir
			}
			err = s.persistLocked(e)
			s.mu.Unlock()
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// carriedNotice introduces a Director comment that predates a fresh start. A
// fresh start gives the Developer a new worktree, so a "changes requested"
// comment about the abandoned attempt's report must not read as the task.
const carriedNotice = "[Carried over: the Director wrote this before a fresh start, about earlier work that is not in this workspace. " +
	"Apply it only where it still fits the task; it does not replace the task.]\n"

func carriedBody(c queuedComment) string {
	if c.Carried {
		return carriedNotice + c.Body
	}
	return c.Body
}

// deliverQueued posts Director comments written before the objective existed.
func (s *Service) deliverQueued(ctx context.Context, e *execution) error {
	logger := s.log.WithName("Service.deliverQueued").WithValues("issue_id", e.request.IssueID)
	for {
		s.mu.Lock()
		if len(e.queued) == 0 {
			s.mu.Unlock()
			return nil
		}
		comment, objectiveID, attempt := e.queued[0], e.view.ObjectiveID, e.view.Attempt
		targets := e.mentioned(comment.Body)
		if comment.Typed {
			targets = e.participantsByID(comment.AgentIDs)
		}
		s.mu.Unlock()
		to := ""
		if len(targets) == 1 {
			to = targets[0].profile.Username
		}
		// A comment belongs to the attempt in which the Director wrote it. When
		// an earlier objective already holds the request, this returns that
		// message and the new sessions still receive the comment below.
		message, err := s.store.PostIssueMessage(ctx, objectiveID, to, comment.Body, comment.ID,
			coordination.MessageBinding{IssueUID: e.request.IssueID, Attempt: cmp.Or(comment.Attempt, attempt)})
		if err != nil {
			logger.Error(err, "Store.PostIssueMessage")
			return fmt.Errorf("deliver Director comment: %w", err)
		}
		if err := s.queueDeliveries(ctx, message.Seq, targets); err != nil {
			logger.Error(err, "Durable.SaveMessageDeliveries")
			return fmt.Errorf("record delivery: %w", err)
		}
		s.mu.Lock()
		e.queued = e.queued[1:]
		for _, p := range targets {
			e.pending[p.duty] = append(e.pending[p.duty], pendingMessage{Seq: message.Seq, Body: carriedBody(comment)})
		}
		err = s.persistLocked(e)
		s.mu.Unlock()
		if err != nil {
			return err
		}
	}
}

// implement runs the assignee until the change is submitted, handed off and
// captured.
func (s *Service) implement(ctx context.Context, e *execution) error {
	s.mu.Lock()
	revising := e.verdict == core.VerdictChangesRequested
	s.mu.Unlock()
	task, err := s.assigneeTask(ctx, e)
	if err != nil {
		return fmt.Errorf("assign the task to %s: %w", e.assignee.profile.Name, err)
	}
	purpose, phase, prompt := purposeImplement, PhaseImplementing, implementPrompt(e, task)
	if revising {
		findings, err := s.reviewFindings(ctx, e)
		if err != nil {
			return err
		}
		purpose, phase, prompt = purposeRevise, PhaseRevising, revisePrompt(e, findings, task)
	}
	before, err := s.lastMessage(ctx, e)
	if err != nil {
		return err
	}
	if _, err := s.turn(ctx, e, &e.assignee, phase, purpose, prompt, ""); err != nil {
		return err
	}
	return s.requireHandoff(ctx, e, before)
}

// answer lets the assignee respond to the Director. A change to the code
// withdraws the approval and needs a new handoff.
func (s *Service) answer(ctx context.Context, e *execution) error {
	before, err := s.lastMessage(ctx, e)
	if err != nil {
		return err
	}
	s.mu.Lock()
	reviewed := slices.Clone(e.trees)
	submitted := e.submitted
	s.mu.Unlock()
	resubmit := ""
	if submitted {
		// The task is already the assignee's, so this changes nothing; it
		// supplies the revision the resubmitting update_task must name.
		task, err := s.assigneeTask(ctx, e)
		if err != nil {
			return fmt.Errorf("assign the task to %s: %w", e.assignee.profile.Name, err)
		}
		resubmit = submitStep(e, task, "a summary of what changed and the exact commands you ran with their results")
	}
	if _, err := s.turn(ctx, e, &e.assignee, PhaseResponding, purposeRespond, respondPrompt(resubmit), ""); err != nil {
		s.withdrawIfChanged(e, reviewed)
		return err
	}
	if !s.withdrawIfChanged(e, reviewed) {
		return nil
	}
	return s.requireHandoff(ctx, e, before)
}

// withdrawIfChanged drops the handoff and approval when the captured content
// differs from what was handed off.
func (s *Service) withdrawIfChanged(e *execution, reviewed []string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.Equal(reviewed, e.trees) {
		return false
	}
	e.submitted, e.verdict, e.view.ApprovedReview = false, "", ""
	s.recordLocked(e, "lifecycle", "Runtime", "Implementation changed; the previous review no longer applies")
	// A failed checkpoint cancels the worker before its next native launch.
	_ = s.persistLocked(e)
	return true
}

// requireHandoff verifies, from durable records, that the assignee submitted
// the task and messaged the reviewer after the given message. One reminder turn
// is allowed.
func (s *Service) requireHandoff(ctx context.Context, e *execution, before int64) error {
	missing, submittedRevision, err := s.missingHandoff(ctx, e, before)
	if err != nil {
		return err
	}
	if missing != "" {
		task, err := s.assigneeTask(ctx, e)
		if err != nil {
			return fmt.Errorf("assign the task to %s: %w", e.assignee.profile.Name, err)
		}
		if _, err := s.turn(ctx, e, &e.assignee, PhaseImplementing, purposeHandoff, handoffPrompt(e, missing, task), ""); err != nil {
			return err
		}
		if missing, submittedRevision, err = s.missingHandoff(ctx, e, before); err != nil {
			return err
		}
	}
	if missing != "" {
		return fmt.Errorf("%w: %s: %s", erp.IssueHandoffIncomplete, e.assignee.profile.Name, missing)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, r := range e.view.Repositories {
		changed = changed || len(r.Files) > 0
	}
	if !changed {
		return fmt.Errorf("%w: %s", erp.IssueNoChange, e.assignee.profile.Name)
	}
	e.submitted, e.verdict, e.view.ApprovedReview = true, "", ""
	e.submittedRevision = submittedRevision
	s.recordLocked(e, "handoff", e.assignee.profile.Name, "Submitted the implementation and sent a handoff to @"+e.reviewer.profile.Username)
	return s.persistLocked(e)
}

func (s *Service) missingHandoff(ctx context.Context, e *execution, before int64) (string, int64, error) {
	tasks, err := s.store.ListTasks(ctx, e.view.ObjectiveID)
	if err != nil {

		return "", 0, err
	}
	var (
		missing  []string
		revision int64
	)
	if len(tasks) != 1 || tasks[0].Status != core.TaskSubmitted || tasks[0].Owner != e.assignee.profile.Username || tasks[0].Revision <= e.submittedRevision {
		missing = append(missing, "the latest revision was not submitted by you with update_task")
	} else {
		revision = tasks[0].Revision
	}
	messages, err := s.store.ListMessages(ctx, e.view.ObjectiveID, before, 0)
	if err != nil {

		return "", 0, err
	}
	sent := slices.ContainsFunc(messages, func(m core.Message) bool {
		return m.From == e.assignee.profile.Username && (m.To == e.reviewer.profile.Username || m.To == "")
	})
	if !sent {
		missing = append(missing, "no handoff message to @"+e.reviewer.profile.Username+" was sent with send_message")
	}
	return strings.Join(missing, "; "), revision, nil
}

// reviewFindings reads the latest blocking review from the store, the record
// of truth for reviews, formatted for a prompt.
func (s *Service) reviewFindings(ctx context.Context, e *execution) (string, error) {
	reviews, err := s.store.ListReviews(ctx, e.view.ObjectiveID)
	if err != nil {
		return "", err
	}
	return latestFindings(reviews), nil
}

// assigneeHandoff returns the assignee's latest message after the given one,
// bounded, and every line of those messages that disputes a finding.
func (s *Service) assigneeHandoff(ctx context.Context, objectiveID, assignee string, after int64) (string, []string, error) {
	messages, err := s.store.ListMessages(ctx, objectiveID, after, 0)
	if err != nil {
		return "", nil, err
	}
	var (
		latest  string
		dispute []string
	)
	for _, m := range messages {
		if m.From != assignee {
			continue
		}
		latest = m.Body
		dispute = append(dispute, disputeLines(m.Body)...)
	}
	return quote(latest, maxQuotedFindings), dispute[:min(len(dispute), maxQuotedLines)], nil
}

// review runs the independent reviewer on the captured snapshot.
func (s *Service) review(ctx context.Context, e *execution) error {
	logger := s.log.WithName("Service.review").WithValues("issue_id", e.request.IssueID)
	s.mu.Lock()
	commits := make([]string, len(e.view.Repositories))
	for i, r := range e.view.Repositories {
		commits[i] = r.SnapshotCommit
	}
	trees := slices.Clone(e.trees)
	answering := e.verdict == core.VerdictApproved
	previous := slices.Clone(e.lastReviewed)
	// The content the reviewer rejected last, resubmitted unchanged: the
	// assignee disputed the findings, added evidence, or did nothing.
	var rejected *rejection
	if e.rejection != nil && slices.Equal(e.rejection.Trees, trees) && !answering {
		rejected = e.rejection
	}
	lastRejection := e.rejection
	s.mu.Unlock()
	// The assignee's answer to the last request for changes. A dispute in it is
	// what the reviewer must weigh; it is read once, before the review turn.
	var dispute []string
	if lastRejection != nil && !answering {
		var err error
		if _, dispute, err = s.assigneeHandoff(ctx, e.view.ObjectiveID, e.assignee.profile.Username, lastRejection.Message); err != nil {
			return err
		}
	}
	for i, checkout := range e.reviewer.checkouts {
		if err := checkout.Show(ctx, commits[i]); err != nil {
			logger.Error(err, "workspace.Show", "repository", checkout.Repository.Name)
			return fmt.Errorf("%w: %w", erp.IssueWorkspaceChanged, err)
		}
	}
	changes := reviewChanges(e, previous, commits)
	var findings string
	if changes != "" {
		var err error
		if findings, err = s.reviewFindings(ctx, e); err != nil {
			return err
		}
	}
	purpose, phase := purposeReview, PhaseReviewing
	prompt, continued := reviewPrompt(e, commits)+reviewDelta(changes, findings), reReviewPrompt(e, changes)
	if answering {
		purpose, phase, prompt, continued = purposeRespond, PhaseResponding, respondPrompt(""), ""
	}
	var note string
	if rejected != nil {
		note += unchangedReviewNote
	}
	if len(dispute) > 0 {
		note += "\n\nThe handoff disputes findings. " + disputeRule
	}
	prompt += note
	if continued != "" {
		continued += note
	}
	prompt += verificationInstructions(e.request.AcceptanceCriteria)
	if continued != "" {
		continued += verificationInstructions(e.request.AcceptanceCriteria)
	}
	verdict, err := s.reviewTurn(ctx, e, phase, purpose, prompt, continued)
	if err != nil {
		return err
	}
	if !answering {
		s.mu.Lock()
		e.lastReviewed = commits
		s.mu.Unlock()
	}
	if verdict == nil && !answering {
		verdict, err = s.reviewTurn(ctx, e, PhaseReviewing, purposeVerdict, verdictPrompt()+verificationInstructions(e.request.AcceptanceCriteria), "")
		if err != nil {
			return err
		}
	}
	if verdict == nil && !answering {
		return fmt.Errorf("%w: %s", erp.IssueReviewMissing, e.reviewer.profile.Name)
	}
	// An approval that leaves criteria unestablished is not accepted, and it is
	// not dropped either: the reviewer is asked once, in the same session, to
	// run the checks it skipped and record them (product finding from the first
	// native run, where a Reviewer approved but cited several commands in one
	// field). A second incomplete approval still fails the issue as before.
	// Criteria left to the Director are not sent back: the reviewer cannot
	// reach their evidence, so another turn could not establish them (AEP-08
	// Attempt 2 spent a turn on exactly that).
	for attempt := 0; verdict != nil && verdict.Verdict == core.VerdictApproved && attempt < maxVerificationFollowUps; attempt++ {
		s.mu.Lock()
		results, established := verifyCriteria(e.view, e.request.AcceptanceCriteria, *verdict)
		s.mu.Unlock()
		if established || onlyOwnerPending(results) {
			break
		}
		s.mu.Lock()
		s.recordLocked(e, "review", e.reviewer.profile.Name, "Approval left criteria unestablished; asking the reviewer to complete the verification")
		s.mu.Unlock()
		next, err := s.reviewTurn(ctx, e, PhaseReviewing, purposeVerify, verificationFollowUpPrompt(e.request.AcceptanceCriteria, results), "")
		if err != nil {
			return err
		}
		if next == nil {
			break
		}
		verdict = next
	}
	for i, checkout := range e.reviewer.checkouts {
		if err := checkout.VerifyReview(ctx, commits[i]); err != nil {
			logger.Error(err, "verify review snapshot", "repository", checkout.Repository.Name)
			s.mu.Lock()
			e.verdict, e.view.ApprovedReview = "", ""
			s.mu.Unlock()
			return ErrStale
		}
	}
	if err := s.verifyUnchanged(ctx, e, trees); err != nil {
		s.mu.Lock()
		e.submitted, e.verdict, e.view.ApprovedReview = false, "", ""
		s.mu.Unlock()
		return fmt.Errorf("verdict discarded: %w", err)
	}
	if verdict == nil {
		return nil
	}
	var deliveries []workspace.Delivery
	if verdict.Verdict == core.VerdictApproved {
		deliveries = s.assessDelivery(ctx, e)
	}
	var lastMessage int64
	if verdict.Verdict == core.VerdictChangesRequested {
		if lastMessage, err = s.lastMessage(ctx, e); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	results, passed := verifyCriteria(e.view, e.request.AcceptanceCriteria, *verdict)
	if class := classifyRejection(results); class.pauses() && verdict.Verdict == core.VerdictChangesRequested {
		// An obstacle, not a defect: no round is used, no revision is requested,
		// and the submitted change stays awaiting review, so a retry re-reviews it.
		// An earlier rejection no longer describes what blocks the execution.
		e.verdict, e.rejection = "", nil
		e.view.Verification = results
		s.traceVerification(e, results, false)
		e.trace.Root().Event("review.blocked", map[string]string{
			"classification": class.Kind, "criteria": strings.Join(class.Criteria, ","), "rounds_used": strconv.Itoa(e.view.ReviewRounds),
			"evidence": "REVIEWER_REPORTED",
		})
		code, action := erp.IssueReviewBlocked, "fix the environment, then retry to review the same change"
		switch class.Kind {
		case BlockerAmbiguity:
			code, action = erp.IssueRequirementAmbiguous, "clarify the acceptance criterion, then retry to review the same change"
		case BlockerOwner:
			code, action = erp.IssueOwnerVerification, "verify those criteria yourself, then retry to review the same change or comment with guidance"
		}
		s.recordLocked(e, "review", e.reviewer.profile.Name, fmt.Sprintf(
			"Review blocked, not a defect (%s): %s could not be verified. No review round used and no revision requested; %s",
			class.Kind, strings.Join(class.Criteria, ", "), action))
		return errors.Join(code, s.persistLocked(e))
	}
	if classes := blockedClasses(results); classes != "" {
		// The assignee can act on these, so the rejection is ordinary; the
		// classes stay on the trace so the Director can see why.
		e.trace.Root().Event("review.blocked", map[string]string{
			"classification": "ACTIONABLE", "blocker_classes": classes, "evidence": "REVIEWER_REPORTED",
		})
	}
	e.view.ReviewRounds++
	e.verdict = verdict.Verdict
	e.view.Verification = results
	s.traceVerification(e, results, verdict.Verdict == core.VerdictApproved && passed)
	if verdict.Verdict == core.VerdictApproved {
		owner := ownerPending(results)
		if !passed && !onlyOwnerPending(results) {
			e.verdict, e.view.ApprovedReview = "", ""
			s.recordLocked(e, "review", e.reviewer.profile.Name, "Approval not accepted: the review did not establish "+
				strings.Join(unresolvedCriteria(results), ", ")+". See the verification for each reason")
			return errors.Join(erp.IssueUnverified, s.persistLocked(e))
		}
		e.view.ApprovedReview = verdict.ID
		e.rejection = nil
		e.recordDelivery(deliveries)
		if len(owner) > 0 {
			// The approval covers what the reviewer could verify. The rest stays
			// BLOCKED in the verification and is never counted as passed: only
			// the Director's own acceptance can stand for it.
			e.trace.Root().Event("review.owner_verification", map[string]string{
				"criteria": strings.Join(owner, ","), "evidence": "REVIEWER_REPORTED",
			})
			s.recordLocked(e, "review", e.reviewer.profile.Name, fmt.Sprintf(
				"Approved the submitted change. %s need the Director's own verification before acceptance; the reviewer could not access their evidence",
				strings.Join(owner, ", ")))
			return s.persistLocked(e)
		}
		s.recordLocked(e, "review", e.reviewer.profile.Name, "Approved the submitted change")
		return s.persistLocked(e)
	}
	e.submitted, e.view.ApprovedReview = false, ""
	current := rejection{Trees: trees, Unresolved: unresolvedCriteria(results), Message: lastMessage, Runs: len(e.view.Runs)}
	if rejected != nil {
		current.Escalated = repeatedRejection(rejected.Unresolved, current.Unresolved, len(dispute) > 0)
	}
	if current.Escalated != "" {
		current.Since, current.Evidence = rejected.Message, assigneeEvidence(e.view, rejected.Runs)
		e.rejection = &current
		e.trace.Root().Event("review.escalated", map[string]string{
			"classification": current.Escalated, "criteria": strings.Join(current.Unresolved, ","),
			"rounds_used": strconv.Itoa(e.view.ReviewRounds), "evidence": "REVIEWER_REPORTED",
		})
		s.recordLocked(e, "review", e.reviewer.profile.Name, escalationText(current))
		return errors.Join(erp.IssueReviewUnresolved, s.persistLocked(e))
	}
	e.rejection = &current
	s.recordLocked(e, "review", e.reviewer.profile.Name, "Requested changes")
	if err := s.persistLocked(e); err != nil {
		return err
	}
	if e.view.ReviewRounds >= s.maxRounds {
		return fmt.Errorf("%w after %d rounds", erp.IssueReviewRounds, e.view.ReviewRounds)
	}
	return nil
}

// Process routes of a persistent turn.
const (
	ProcessReused  = "REUSED"
	ProcessStarted = "STARTED"
)

func processRoute(report collaboration.TurnReport) string {
	switch {
	case report.Transport != agent.TransportPersistent:
		return ""
	case report.ProcessReused:
		return ProcessReused
	}
	return ProcessStarted
}

// reviewTurn runs one reviewer turn and returns the verdict that turn
// recorded, or nil when it recorded none.
func (s *Service) reviewTurn(ctx context.Context, e *execution, phase Phase, purpose, prompt, continued string) (*core.Review, error) {
	report, err := s.turn(ctx, e, &e.reviewer, phase, purpose, prompt, continued)
	if err != nil {
		return nil, err
	}
	reviews, err := s.store.ListReviews(ctx, e.view.ObjectiveID)
	if err != nil {

		return nil, err
	}
	for _, review := range slices.Backward(reviews) {
		if review.TurnID == report.TurnID {
			return &review, nil
		}
	}
	return nil, nil
}

// verifyUnchanged refuses a verdict or acceptance when the assignee's
// worktrees no longer hold the captured content.
func (s *Service) verifyUnchanged(ctx context.Context, e *execution, trees []string) error {
	logger := s.log.WithName("Service.verifyUnchanged").WithValues("issue_id", e.request.IssueID)
	if len(trees) != len(e.assignee.checkouts) {
		return ErrStale
	}
	for i, checkout := range e.assignee.checkouts {
		tree, err := checkout.Tree(ctx)
		if err != nil {
			logger.Error(err, "workspace.Tree", "repository", checkout.Repository.Name)
			return err
		}
		if tree != trees[i] {
			return fmt.Errorf("%w in %s", ErrStale, checkout.Repository.Name)
		}
	}
	return nil
}

func (s *Service) lastMessage(ctx context.Context, e *execution) (int64, error) {
	var last int64
	for {
		messages, err := s.store.ListMessages(ctx, e.view.ObjectiveID, last, 0)
		if err != nil {

			return 0, err
		}
		if len(messages) == 0 {
			return last, nil
		}
		last = messages[len(messages)-1].Seq
	}
}

// turn runs one native turn of a participant. Pending Director comments for the
// participant travel in the prompt and are restored when the turn fails. After
// every assignee turn the actual worktree change is captured.
// turn runs one native turn with prompt. continued, when not empty, is a shorter
// prompt that relies on the participant's native session; it replaces prompt only
// when that session will be resumed.
func (s *Service) turn(ctx context.Context, e *execution, p *participant, phase Phase, purpose, prompt, continued string) (result collaboration.TurnReport, resultErr error) {
	logger := s.log.WithName("Service.turn").WithValues("issue_id", e.request.IssueID, "agent_id", p.profile.ID, "purpose", purpose)
	var none collaboration.TurnReport
	if err := s.progress(e, phase, fmt.Sprintf("%s: %s", p.profile.Name, purpose)); err != nil {
		return none, err
	}
	trace := s.traceAttempt(e)
	e.turnSeq++
	turnKey := "turn:" + strconv.Itoa(e.turnSeq)
	turnStarted := time.Now()
	turnParent := e.span
	if turnParent == nil {
		turnParent = e.runSpan
	}
	profile := s.nativeProfile(ctx, p.profile.Harness)
	turnSpan := trace.Start(turnParent, "AGENT", "agent.turn", observability.SourceAeRuntime, turnKey, map[string]string{
		"phase": string(phase), "purpose": strings.ReplaceAll(purpose, " ", "_"), "duty": strings.ToUpper(string(p.duty)),
		"harness": identifierOr(p.profile.Harness, "unknown"), "native_profile": profile,
	})
	defer turnSpan.End(observability.SpanStatusFailed, map[string]string{"error_code": "FAILED"}) // no-op once the turn is recorded
	binary, model, err := s.harness(ctx, p.profile.Harness, p.profile.Model)
	if err != nil {
		logger.Error(err, "Harness")
		s.recordModelRejection(e, p, err)
		return none, fmt.Errorf("%s: %w", p.profile.Name, err)
	}
	launch, err := s.launchConfig(ctx, p, binary.Kind, profile)
	if err != nil {
		logger.Error(err, "LaunchConfig")
		return none, fmt.Errorf("%s: %w", p.profile.Name, err)
	}
	budgetCap, err := s.budgetGate(ctx, e, trace, turnSpan, p.profile.Harness)
	if err != nil {
		return none, err
	}
	simulated := binary.Simulated()
	agentSnapshot := trace.Agent(p.profile.ID, p.profile.Role, p.profile.Harness)
	dirs := make([]string, 0, len(p.checkouts))
	for _, c := range p.checkouts {
		if err := c.VerifyBinding(ctx); err != nil {
			return none, fmt.Errorf("%w: %w", erp.IssueWorkspaceChanged, err)
		}
		if p.duty == core.DutyAssignee && e.request.CommitPolicy == working.NoCommits {
			if err := c.VerifyNoCommits(ctx); err != nil {
				return none, fmt.Errorf("%w: %w", erp.IssueCommitPolicy, err)
			}
		}
		dirs = append(dirs, c.Dir)
	}
	selectSpan := trace.Start(turnSpan, "KNOWLEDGE", "knowledge.select", observability.SourceAeRuntime, turnKey+":knowledge", nil)
	knowledge, err := s.turnKnowledge(ctx, e, p, dirs, purpose)
	selectSpan.End(spanStatus(err), errorAttributes(err))
	if err != nil {
		logger.Error(err, "Knowledge")
		return none, fmt.Errorf("%w: %s: %w", erp.KnowledgeFailed, p.profile.Name, err)
	}
	if knowledge.Release != nil {
		defer func() {
			if err := knowledge.Release(); err != nil {
				logger.Error(err, "Knowledge.Release")
				resultErr = errors.Join(resultErr, fmt.Errorf("release knowledge: %w", err))
			}
		}()
	}
	s.mu.Lock()
	comments := slices.Clone(e.pending[p.duty])
	snap := e.contextSnapshots[p.duty]
	s.mu.Unlock()
	instructionText := instructions(e, p, knowledge, snap)
	// A resumed native session already holds its bootstrap, the objective and
	// its earlier turns, so it gets only what is new (M1 incremental context).
	resumes := s.resumesSession(ctx, p, binary, launch, instructionText)
	if continued != "" && resumes {
		prompt = continued
	}
	addDirs := slices.Clone(dirs[1:])
	parts := []promptPart{newPromptPart("phase_prompt", "phase prompt for "+purpose, prompt)}
	// appendPart grows the prompt and records the addition as its own measured
	// component, so a turn's context can be explained part by part.
	appendPart := func(key, reason, text string) {
		prompt += text
		parts = append(parts, newPromptPart(key, reason, text))
	}
	if knowledge.Directory != "" {
		addDirs = append(addDirs, knowledge.Directory)
		appendPart("knowledge_directory", "run-scoped on-demand knowledge location", "\n\nOn-demand knowledge is available for this turn in: "+knowledge.Directory+". The index lists the resolved file path of each document; open that path directly instead of listing or searching the directory.")
	}

	selected := snap
	selected.LoadedDocuments = slices.Clone(knowledge.Loaded)
	selected.AvailableDocuments = slices.Clone(knowledge.Available)
	selected.KnowledgeIndex = knowledge.Index
	if knowledge.Index != "" && knowledge.Index != snap.KnowledgeIndex {
		appendPart("discovery_index_update", "the knowledge index changed since the session bootstrap", "\n\nCurrent on-demand discovery index (read only relevant documents):\n"+knowledge.Index)
	}
	if !resumes {
		appendPart("objective_context", "the objective, for a native session that does not hold it yet", objectiveContext(e, !criteriaInPrompt(p, purpose)))
	}
	if text := environmentPrompt(p, e.request); text != "" {
		appendPart("environment_limits", "what the worktrees lack for their checks", text)
	}
	if profile == profileLean {
		appendPart("lean_read_guidance", "scoped reads", "\n\nUse filtered CLI searches and scoped file ranges. Open only relevant on-demand knowledge.")
	}
	if e.view.Attempt > e.firstAttempt() {
		appendPart("recovery_checkpoint", "retry in existing worktrees: changed files and verified criteria only", recoveryPrompt(e))
	}
	if len(comments) > 0 {
		bodies := make([]string, len(comments))
		for i, m := range comments {
			bodies[i] = m.Body
		}
		appendPart("director_messages", "Director messages pending for this duty", "\n\nDirector message(s) for you. Address them and reply with send_message to \"human\":\n- "+strings.Join(bodies, "\n- "))
	}
	fetched, err := s.unreadPart(ctx, e, p, purpose, comments, appendPart)
	if err != nil {
		return none, err
	}
	access := agent.AccessImplement
	if p.duty == core.DutyReviewer {
		access = agent.AccessReview
	}

	var turnID string
	meter := agent.NewContextMeter(knowledge.Index)
	requests := newRequestTracer(turnSpan.EventOnce, agent.NewRequestLedger())
	meter.Metrics.BootstrapBytes = len(instructionText)
	meter.Metrics.PhasePromptBytes = len(prompt)
	meter.Metrics.RoleBytes = len(snap.RoleInstructions)
	meter.Metrics.KnowledgeBytes = len(snap.BootstrapContent)
	meter.Metrics.IndexBytes = len(snap.KnowledgeIndex)
	meter.Metrics.ConfigurationBytes = len(snap.EffectiveInstructions) - meter.Metrics.RoleBytes - meter.Metrics.KnowledgeBytes - meter.Metrics.IndexBytes
	meter.Metrics.SelectedDocuments = len(selected.LoadedDocuments)
	meter.Metrics.AvailableDocuments = len(selected.AvailableDocuments)
	traceContext(trace, selectSpan, selected, meter.Metrics, true)
	observer := agent.NewObserver(agent.Kind(strings.ToUpper(p.profile.Harness)))
	turnSpan.Event("effort.requested", map[string]string{
		"configured_effort": identifierOr(p.profile.Effort, "default"),
		"requested_effort":  identifierOr(p.profile.Effort, "default"),
		"effective_effort":  "UNAVAILABLE", "evidence": "AE_RUNTIME",
	})
	persistent, declined := s.persistentTurn(ctx, p.profile.Harness, budgetCap)
	stopHeartbeat := s.startHeartbeat(ctx, e)
	turnCtx, guard := guardTurn(ctx, agent.Kind(strings.ToUpper(p.profile.Harness)), s.limits)
	report, err := s.turns.RunTurn(turnCtx, collaboration.TurnRequest{
		ParticipantID: p.id,
		Trigger:       core.TriggerHuman,
		Prompt:        prompt,
		Instructions:  instructionText,
		Binary:        binary,
		Access:        access,
		AddDirs:       addDirs,
		LeaseFiles:    e.leases,
		Traceparent:   trace.Traceparent(turnSpan),
		OnSession:     func(id string) { trace.BindSession(turnSpan, id) },
		MaxBudgetUSD:  budgetCap,
		Effort:        p.profile.Effort,
		Launch:        launch,
		Persistent:    persistent,
		Binding: coordination.RunBinding{
			ExecutionUID:      e.uid,
			Attempt:           e.view.Attempt,
			Purpose:           purpose,
			AdditionalDirs:    slices.Clone(dirs[1:]),
			KnowledgeRevision: knowledge.Revision,
			Model:             model,
			Effort:            p.profile.Effort,
			AssignedGroups:    append([]string{}, p.profile.AssignedGroups...),
		},
		OnStart: func(id, sessionID string) error {
			turnID = id
			s.mu.Lock()
			defer s.mu.Unlock()
			if sessionID != "" && !slices.Contains(e.sessions, sessionID) {
				e.sessions = append(e.sessions, sessionID)
			}
			e.view.Runs = append(e.view.Runs, Run{
				TurnID:             id,
				Attempt:            e.view.Attempt,
				Context:            meter.Metrics,
				VerificationParent: verificationParent(e.view.Runs, purpose),
				Duty:               p.duty,
				AgentID:            p.profile.ID,
				AgentName:          p.profile.Name,
				Harness:            p.profile.Harness,
				Purpose:            purpose,
				RequestedModel:     model,
				ConfiguredEffort:   p.profile.Effort,
				RequestedEffort:    p.profile.Effort,
				EffortCheck:        agent.ModelUnavailable,
				NativeProfile:      profile,
				BinaryVersion:      binary.Version,
				State:              "RUNNING",
				StartedAt:          now(),
				Usage:              []Usage{},
				KnowledgeVersion:   knowledge.Version,
				KnowledgeRevision:  knowledge.Revision,
			})
			s.recordLocked(e, "run", p.profile.Name, fmt.Sprintf("Started %s run on %s", purpose, p.profile.Harness))
			return s.persistLocked(e)
		},
		OnEvent: func(event agent.Event) error {
			event = agent.DecodeEvent(event)
			if event.Type == "context.launch" {
				var launch struct {
					Resumed  bool `json:"resumed"`
					Injected int  `json:"injected"`
				}
				if json.Unmarshal(event.Raw, &launch) == nil {
					meter.Metrics.Resumed = launch.Resumed
					meter.Metrics.InjectedBootstrapBytes = launch.Injected
					if !launch.Resumed {
						meter.Metrics.InjectedDocuments = len(snap.LoadedDocuments)
					}
				}
			}
			if event.NativeID != "" {
				// A new native thread learns its ID here; binding is idempotent.
				trace.BindSession(turnSpan, event.NativeID)
			}
			if observed, ok := agent.ObservedModel(event); ok {
				s.recordEffectiveModel(e, p, turnID, turnSpan, model, binary.Version, observed)
			}
			if observed, ok := agent.ObservedEffort(event); ok {
				s.recordEffectiveEffort(e, p, turnID, turnSpan, p.profile.Effort, observed)
			}
			meter.Observe(event)
			requests.observe(event)
			s.mu.Lock()
			for i := range e.view.Runs {
				if e.view.Runs[i].TurnID == turnID {
					e.view.Runs[i].Context = meter.Metrics
				}
			}
			e.unsaved = true // counters move, and the model or effort may be new
			s.mu.Unlock()
			if event.Type == "context.launch" {
				return nil
			}
			observations := observer.Observe(event)
			guard.observe(event, observations)
			payload, err := json.Marshal(append([]agent.Observation{}, observations...))
			if err != nil {
				return err
			}
			s.observed(e, p, turnID, event.Seq, observations)
			entry := store.ExecutionEvent{
				TurnID:   turnID,
				Sequence: event.Seq,
				Kind:     event.Type,
				Payload:  string(payload),
				At:       now(),
			}
			// Terminal provider events can arrive while cancellation drains the native stream.
			eventCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), checkpointTimeout)
			defer cancel()
			return s.events.Enqueue(eventCtx, entry)
		},
		BeforeFinish: s.events.Flush,
	})
	stopHeartbeat()
	stopped := guard.end()
	if err != nil {
		logger.Error(err, "Turns.RunTurn")
	}
	if report.State == "SUCCEEDED" || ctx.Err() != nil {
		stopped = nil // the turn finished first, or the Director stopped it
	}
	if stopped != nil {
		report.Error = stopped.Error()
		turnSpan.Event("turn.limit", map[string]string{"limit": stopped.limit, "detail": stopped.detail, "evidence": "AE_RUNTIME"})
	}
	if declined != "" && report.Transport == "" {
		// The Director asked for a persistent session and the runtime declined
		// it before dispatch: the turn is a fallback with a recorded reason.
		report.Transport, report.FallbackReason = agent.TransportFallback, declined
	}
	err = errors.Join(err, s.finishRun(e, p, turnID, report, err))
	turnState := report.State
	if err != nil && turnState == "" {
		turnState = "FAILED"
	}
	s.traceTurnOutcome(ctx, e, trace, turnSpan, selectSpan, turnKey, turnID, agentSnapshot, string(phase), simulated, turnStarted, meter, requests, turnState,
		turnContext{parts: parts, fingerprint: contextFingerprint(instructionText, prompt)}, selected, snap)

	var captureErr error
	if p.duty == core.DutyAssignee {
		// Capture partial work even when the turn was stopped or failed.
		captureCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), captureTimeout)
		defer cancel()
		captureErr = s.capture(captureCtx, e)
	}
	if stopped != nil {
		err = errors.Join(stopped, err)
	}
	if err == nil && report.State != "SUCCEEDED" {
		failure := erp.IssueNativeRunFailed
		if report.ModelRejected {
			failure = erp.IssueModelUnavailable
		}
		err = fmt.Errorf("%w: %s", failure, report.Error)
	}
	if err != nil {
		// A turn the Director or a shutdown interrupted never failed the
		// delivery: the messages stay queued for the next turn.
		if ctx.Err() == nil && report.State != "INTERRUPTED" {
			s.settleDeliveries(ctx, p, comments, store.MessageDeliveryFailed, turnID, PublicError(err).Error())
		}
		return report, fmt.Errorf("%s %s run did not succeed: %w", p.profile.Name, purpose, err)
	}
	if fetched > 0 {
		// The unread messages reached the agent in its prompt; record that, as
		// the read_messages call they replace would have. A failure only means
		// they are shown again next turn.
		markCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), checkpointTimeout)
		defer cancel()
		if markErr := s.store.MarkFetched(markCtx, p.id, fetched); markErr != nil {
			logger.Error(markErr, "MarkFetched")
		}
	}
	if len(comments) > 0 {
		s.settleDeliveries(ctx, p, comments, store.MessageDeliveryDelivered, turnID, "")
		s.mu.Lock()
		e.pending[p.duty] = e.pending[p.duty][len(comments):]
		err = s.persistLocked(e)
		s.mu.Unlock()
	}
	return report, errors.Join(captureErr, err)
}

// observed adds native actions to the execution while the turn runs.
// recordEffectiveModel keeps what the native stream says it ran next to what
// was requested. A mismatch is a warning, never a failure: the harness chose
// the model, and the Director needs to know that the Team profile was not
// honoured (audit finding F-04). Evidence is OBSERVED from the init event.
func (s *Service) recordEffectiveModel(e *execution, p *participant, turnID string, span *tracing.Span, requested, binaryVersion, observed string) {
	check := agent.CheckModel(requested, observed)
	s.mu.Lock()
	for i := range e.view.Runs {
		if e.view.Runs[i].TurnID == turnID {
			e.view.Runs[i].EffectiveModel, e.view.Runs[i].ModelCheck = observed, check
		}
	}
	if check == agent.ModelMismatch {
		s.recordLocked(e, "model", "Runtime", fmt.Sprintf("%s ran %s but %s was requested", p.profile.Name, observed, requested))
	}
	s.mu.Unlock()
	span.Event("model.effective", map[string]string{
		"requested_model": identifierOr(requested, "default"), "effective_model": identifierOr(observed, "unknown"),
		"check": check, "binary_version": identifierOr(binaryVersion, "unknown"), "evidence": "OBSERVED",
	})
}

func (s *Service) recordEffectiveEffort(e *execution, p *participant, turnID string, span *tracing.Span, requested, observed string) {
	check := agent.CheckEffort(requested, observed)
	s.mu.Lock()
	for i := range e.view.Runs {
		if e.view.Runs[i].TurnID == turnID {
			e.view.Runs[i].EffectiveEffort, e.view.Runs[i].EffortCheck = observed, check
		}
	}
	if check == agent.ModelMismatch {
		s.recordLocked(e, "effort", "Runtime", fmt.Sprintf("%s ran effort %s but %s was requested", p.profile.Name, observed, requested))
	}
	s.mu.Unlock()
	span.Event("effort.effective", map[string]string{
		"requested_effort": identifierOr(requested, "default"), "effective_effort": observed,
		"check": check, "evidence": "OBSERVED",
	})
}

func (s *Service) observed(e *execution, p *participant, turnID string, sequence int, observations []agent.Observation) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.appendObservations(e, p, turnID, sequence, now(), observations) {
		s.changedLocked(e)
	}
}

func (s *Service) appendObservations(e *execution, p *participant, turnID string, sequence int, at string, observations []agent.Observation) bool {
	for i := range e.view.Runs {
		if e.view.Runs[i].TurnID == turnID {
			if sequence <= e.view.Runs[i].Events {
				return false
			}
			e.view.Runs[i].Events = sequence
			e.unsaved = true
		}
	}
	for _, o := range observations {
		if o.Kind == agent.ObservedCommand || (o.Kind == agent.ObservedDenied && o.Command != "") {
			e.view.Commands = append(e.view.Commands, Command{
				TurnID:     turnID,
				Duty:       p.duty,
				AgentName:  p.profile.Name,
				Command:    o.Command,
				ExitCode:   o.ExitCode,
				Failed:     o.Failed,
				Succeeded:  o.Succeeded,
				Background: o.Background,
				Test:       o.Kind == agent.ObservedCommand && isTestCommand(o.Command),
				Output:     o.Output,
				At:         at,
				Source:     o.Source,
				BatchIndex: o.BatchIndex,
				BatchSize:  o.BatchSize,
			})
			if over := len(e.view.Commands) - maxCommands; over > 0 {
				e.view.Commands = slices.Delete(e.view.Commands, 0, over)
			}
		}
		s.recordLocked(e, string(o.Kind), p.profile.Name, describe(o))
		e.view.Activity[len(e.view.Activity)-1].At = at
	}
	return len(observations) > 0
}

func (s *Service) finishRun(e *execution, p *participant, turnID string, report collaboration.TurnReport, runErr error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, message := report.State, report.Error
	if runErr != nil {
		state, message = "FAILED", ErrExecutionFailed.Error()
	}
	for i := range e.view.Runs {
		run := &e.view.Runs[i]
		if run.TurnID != turnID {
			continue
		}
		run.State, run.Error, run.EndedAt = state, message, now()
		if run.ModelCheck == "" {
			run.ModelCheck = agent.ModelUnavailable // the stream never named a model
		}
		run.FinalText, run.ToolFailures = report.FinalText, report.ToolFailures
		run.EvidencePath, run.EvidenceSHA256 = report.EvidencePath, report.EvidenceSHA256
		run.NativeSessionID = report.NativeSessionID
		run.Transport, run.TransportReason, run.UsageUnverified = report.Transport, report.FallbackReason, report.UsageUnverified
		run.ProcessRoute = processRoute(report)
		run.CommandTelemetry, run.CommandTelemetryReason = report.CommandTelemetry, report.CommandTelemetryReason
		run.CommandsReconciled = report.CommandsReconciled
	}
	switch route := processRoute(report); {
	case report.Transport == agent.TransportFallback:
		s.recordLocked(e, "session", "Runtime", fmt.Sprintf("%s ran per-turn instead of in a persistent session (%s)", p.profile.Name, report.FallbackReason))
	case route != "":
		s.recordLocked(e, "session", "Runtime", fmt.Sprintf("%s's turn %s a persistent native process for session %s", p.profile.Name, strings.ToLower(route), report.NativeSessionID))
	}
	if note := commandTelemetryNote(p.profile.Name, report); note != "" {
		s.recordLocked(e, "telemetry", "Runtime", note)
	}
	text := "Run " + state
	if message != "" {
		text += ": " + message
	}
	s.recordLocked(e, "run", p.profile.Name, text)
	return s.persistLocked(e)
}

// capture records the assignee's actual change in every linked repository.
func (s *Service) capture(ctx context.Context, e *execution) error {
	logger := s.log.WithName("Service.capture").WithValues("issue_id", e.request.IssueID)
	snapshots := make([]workspace.Snapshot, len(e.assignee.checkouts))
	paths := make([]string, len(e.assignee.checkouts))
	// A snapshot commit records a tree at one moment, so capturing the same tree
	// again would name a different commit that no reviewer has seen. A turn that
	// changed nothing, such as an answer to the Director, keeps the snapshot the
	// reviewer approved.
	unchanged := make([]bool, len(e.assignee.checkouts))
	s.mu.Lock()
	recorded := slices.Clone(e.trees)
	hasSnapshot := make([]bool, len(e.assignee.checkouts))
	for i := range hasSnapshot {
		hasSnapshot[i] = i < len(e.view.Repositories) && e.view.Repositories[i].SnapshotCommit != ""
	}
	s.mu.Unlock()
	for i, checkout := range e.assignee.checkouts {
		if e.request.CommitPolicy == working.NoCommits {
			if err := checkout.VerifyNoCommits(ctx); err != nil {
				return fmt.Errorf("%w: %w", erp.IssueCommitPolicy, err)
			}
		}
		if i < len(recorded) && recorded[i] != "" && hasSnapshot[i] {
			tree, err := checkout.Tree(ctx)
			if err != nil {
				logger.Error(err, "workspace.Tree", "repository", checkout.Repository.Name)
				return fmt.Errorf("inspect %s: %w", checkout.Repository.Name, err)
			}
			if tree == recorded[i] {
				unchanged[i] = true
				continue
			}
		}
		snapshot, err := checkout.Capture(ctx, "Agentic Engineering snapshot: "+e.request.IssueKey+" "+e.request.Title)
		if err != nil {
			logger.Error(err, "workspace.Capture", "repository", checkout.Repository.Name)
			return fmt.Errorf("capture change in %s: %w", checkout.Repository.Name, err)
		}
		snapshots[i] = snapshot
		if !snapshot.Changed() {
			continue
		}
		paths[i] = filepath.Join(s.evidenceDir, e.view.ObjectiveID+"-"+snapshot.Commit+".patch")
		if err := writePatch(paths[i], snapshot.Patch); err != nil {
			logger.Error(err, "os.WriteFile", "path", paths[i])
			return fmt.Errorf("write patch evidence: %w", err)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e.trees = make([]string, len(snapshots))
	for i, snapshot := range snapshots {
		if unchanged[i] {
			e.trees[i] = recorded[i]
			continue
		}
		e.trees[i] = snapshot.Tree
		state := &e.view.Repositories[i]
		state.SnapshotCommit, state.Files, state.PatchPath = snapshot.Commit, snapshot.Files, paths[i]
		state.Patch, state.PatchSHA256, state.PatchTruncated = snapshot.Patch, snapshot.PatchSHA256, false
		if len(state.Patch) > maxPatchPreview {
			state.Patch, state.PatchTruncated = strings.ToValidUTF8(state.Patch[:maxPatchPreview], ""), true
		}
		if !snapshot.Changed() {
			state.PatchSHA256 = ""
		}
	}
	return s.persistLocked(e)
}

func (s *Service) progress(e *execution, phase Phase, detail string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.view.Phase == PhaseStopping {
		return context.Canceled
	}
	e.transition(phase, detail)
	return s.persistLocked(e)
}

func projectName(req StartRequest) string {
	if name := strings.TrimSpace(req.ProjectName); name != "" {
		return name
	}
	return req.ProjectID
}

func instructions(e *execution, p *participant, k Knowledge, snap ExecutionContextPreview) string {
	peer, duty, peerDuty := &e.reviewer, "ASSIGNEE (implementation)", "independent reviewer"
	if p.duty == core.DutyReviewer {
		peer, duty, peerDuty = &e.assignee, "INDEPENDENT REVIEWER", "assignee"
	}
	var repositories strings.Builder
	for _, c := range p.checkouts {
		fmt.Fprintf(&repositories, "- %s: %s (base commit %s)\n", c.Repository.Name, c.Dir, c.Base)
	}
	var base strings.Builder
	fmt.Fprintf(&base, `You are %s (@%s), a Team agent with the role %s. On this objective your duty is %s.
Your teammate is %s (@%s), the %s. "human" is the Director, who alone accepts work.

Collaborate only through the agentic_engineering MCP tools (get_objective, read_messages, send_message, claim_task, update_task, submit_review). Each turn's prompt gives you what the runtime already holds: the objective when your session does not have it yet, your task and its revision, and your unread messages. Call get_objective or read_messages only for something it did not give you.

Repositories of this objective. These are the exact worktrees assigned to you:
%s
Rules:
- Work only inside these worktrees. Do not push, merge, rebase or switch branches. The commit policy is %s; leave HEAD unchanged under NO_COMMITS. The reviewer must leave the review worktree unchanged.
- Your harness already loaded the AGENTS.md or CLAUDE.md of your working directory; do not read it again. Before working in another of these repositories, read its AGENTS.md or CLAUDE.md when present and not already in your context.
- The issue's constraints take precedence over generic steps here and in your role guidance: when the issue limits which checks to run, follow the issue and report what you did not run and why.
- Never bypass native permissions or sandboxes. If a command is refused, use a simpler command (one command per call) or report the limitation.
- Report only commands you actually ran, with their observed results.
%s`,
		p.profile.Name, p.profile.Username, p.profile.Role, duty,
		peer.profile.Name, peer.profile.Username, peerDuty,
		repositories.String(), e.request.CommitPolicy, bindingNotice)

	if p.duty == core.DutyAssignee && agent.Kind(strings.ToUpper(p.profile.Harness)) == agent.Codex {
		base.WriteString(codexGitMetadataRule)
	}
	if snap.EffectiveInstructions != "" {
		fmt.Fprintf(&base, "\n%s", snap.EffectiveInstructions)
		return base.String()
	}
	fmt.Fprintf(&base, `
Engineering Knowledge %s (pack status: %s, revision: %s). Documents marked draft are provisional; approved rules are binding.
%s
On-demand knowledge index (read a document only when relevant):
%s`, k.Version, k.Status, k.Revision, k.Bootstrap, k.Index)
	return base.String()
}

// codexGitMetadataRule tells a Codex assignee what its workspace-write sandbox
// does: the worktree is writable, but its Git metadata (index, HEAD, and the
// shared object store) lies outside it, so staging and committing are refused
// whatever the commit policy says. Granting that metadata would also expose the
// canonical repository's refs and every other worktree, so the sandbox is left
// alone; the runtime captures the worktree itself.
//
// The refusal is binding (AuthorityRuntimeSafety); "do not try them" is advice
// (AuthorityRuntimeGit guidance for efficiency): a task or Director may ask for
// the attempt as a probe, because a refused attempt widens nothing. The
// refusal is then reported as observed, never worked around.
const codexGitMetadataRule = "- Your Codex sandbox cannot write Git metadata: `git add` and `git commit` are refused whatever the commit policy says. You never need them: the runtime captures and delivers your worktree changes; inspect them with `git diff` and `git status`. Attempt them only when the task or the Director asks you to probe them, then report the refusal exactly and never work around it.\n"

const (
	maxRecoveryFiles    = 24
	maxRecoveryEvidence = 200
)

// recoveryPrompt is the compact checkpoint of a retry: what changed, what was
// verified and what the reviewer asked for. The objective and its history stay
// available through MCP, so no transcript or diff is replayed.
func recoveryPrompt(e *execution) string {
	var prompt strings.Builder
	prompt.WriteString("\n\nThis is a retry in existing worktrees. Get the objective and check current Git status and files before editing. Preserve partial edits. Use the following checkpoint as a starting point, since the worktree may be newer.\n")
	remaining := maxRecoveryFiles
	for _, repo := range e.view.Repositories {
		for _, file := range repo.Files {
			if remaining == 0 {
				break
			}
			fmt.Fprintf(&prompt, "- changed %s: %s\n", repo.Name, file.Path)
			remaining--
		}
	}
	for _, result := range e.view.Verification {
		evidence := result.Evidence
		if len(evidence) > maxRecoveryEvidence {
			evidence = strings.ToValidUTF8(evidence[:maxRecoveryEvidence], "") + "…"
		}
		fmt.Fprintf(&prompt, "- %s %s: %s\n", result.ID, result.Status, evidence)
	}
	if e.verdict == core.VerdictChangesRequested {
		prompt.WriteString("- The reviewer requested changes. Read the findings with read_messages.\n")
	}
	return prompt.String()
}

// submitStep is the closing step of every assignee prompt. The two calls are
// independent, so the agent can make them in one model request.
func submitStep(e *execution, task core.Task, evidence string) string {
	return fmt.Sprintf(`Finish with two calls in the same step: update_task for task %q with expected_revision %d, status "SUBMITTED" and %s; and send_message to %q with a handoff: what changed, where, and how to verify it.`,
		task.ID, task.Revision, evidence, e.reviewer.profile.Username)
}

// verifyStep asks for verification that honours the issue's constraints, which
// take precedence over generic "run the tests" guidance (AEP-09 finding B4).
const verifyStep = "Verify it with the checks the acceptance criteria and the repository call for. When the issue restricts checks, follow the issue and say what you did not run."

func implementPrompt(e *execution, task core.Task) string {
	return fmt.Sprintf(`Implement the issue now. The runtime has claimed task %q for you (status %s, revision %d); the objective and your unread messages are in your context.
1. Make the change in your worktrees, in every repository the issue requires.
2. %s
3. %s`, task.ID, task.Status, task.Revision, verifyStep,
		submitStep(e, task, "a summary listing changed files, the exact commands you ran with their results, and known gaps"))
}

func revisePrompt(e *execution, findings string, task core.Task) string {
	return actionableRevision(findings) + `The independent reviewer requested changes. Preserve existing workspace changes.
1. Address each finding: fix it, or dispute it. ` + selfCheckRule + ` You need not change code only to satisfy a preference. To dispute a finding, add a line to your handoff that starts with "DISPUTE:", names the finding, and gives your reasoning and evidence (the commands you ran and their results).
2. ` + verifyStep + `
3. ` + submitStep(e, task, "new evidence")
}

func handoffPrompt(e *execution, missing string, task core.Task) string {
	return fmt.Sprintf(`Your handoff is incomplete: %s.
Do not redo finished work. %s`, missing, submitStep(e, task, "your verification evidence"))
}

func reviewPrompt(e *execution, commits []string) string {
	var changes strings.Builder
	for i, c := range e.reviewer.checkouts {
		fmt.Fprintf(&changes, "- %s: in %s run `git diff %s %s`\n", c.Repository.Name, c.Dir, c.Base, commits[i])
	}
	return fmt.Sprintf(`Independently review the change submitted by "%s". The objective and the assignee's handoff are in your context.
1. The exact submitted change is checked out in your worktrees:
%s2. Check it against the acceptance criteria and look for defects. `+reviewVerifyStep+` Do not modify the implementation.
3. Finish by calling submit_review once: verdict "APPROVED" or "CHANGES_REQUESTED", your findings in summary, and the commands you ran with their results in verification. `+blockingRule,
		e.assignee.profile.Username, changes.String())
}

// reviewChanges lists, per repository, the diff since the reviewer's previous
// review of this execution. Empty when there was no earlier review or nothing
// changed.
func reviewChanges(e *execution, previous, commits []string) string {
	if len(previous) != len(commits) || len(commits) != len(e.reviewer.checkouts) {
		return ""
	}
	var changes strings.Builder
	for i, c := range e.reviewer.checkouts {
		if previous[i] != "" && previous[i] != commits[i] {
			fmt.Fprintf(&changes, "- %s: since the previous review run `git diff %s %s`\n", c.Repository.Name, previous[i], commits[i])
		}
	}
	return changes.String()
}

// reviewDelta extends the full review prompt for a reviewer that starts a new
// native session after an earlier review: that session remembers nothing, so it
// gets the latest findings and what changed since, besides the full change.
func reviewDelta(changes, findings string) string {
	if changes == "" {
		return ""
	}
	return "\n\nAn earlier snapshot of this change was reviewed. " + findings +
		"What changed since that review:\n" + changes +
		"Re-check those findings against that difference first, then review the whole change against every acceptance criterion."
}

// reReviewPrompt continues the reviewer's own native session after a revision.
// The session already holds the requirements, the earlier diff and the findings
// it raised, so only what changed is sent, as a person continuing the
// conversation would. Used only when the session will be resumed.
func reReviewPrompt(e *execution, changes string) string {
	if changes == "" {
		return ""
	}
	return fmt.Sprintf(`"%s" revised the change you reviewed. The new handoff is in your context.
1. What changed since your previous review:
%s2. Re-check each finding you raised against that difference first, then confirm every acceptance criterion still holds. `+reviewVerifyStep+` Do not modify the implementation.
3. Finish by calling submit_review once: verdict "APPROVED" or "CHANGES_REQUESTED", your findings in summary, and the commands you ran with their results in verification. `+blockingRule,
		e.assignee.profile.Username, changes)
}

// reviewVerifyStep asks the reviewer for its own verification within the
// issue's constraints. Steps the issue gives the assignee for its own worktree
// say nothing about a committed snapshot (AEP-09: the reviewer ran an
// uncommitted git diff of README.md, which was empty in its snapshot).
const reviewVerifyStep = "Verify it yourself with the checks the criteria and the repository call for, within the issue's constraints. " +
	"Steps the issue gives the assignee for its own worktree, such as an uncommitted diff, do not apply to this snapshot: use the diff above."

// Review rules shared by the review prompts. The reviewer judges the change
// against the issue, and weighs a dispute instead of repeating a finding.
const (
	blockingRule = "Request changes only for blocking defects against the acceptance criteria or the applicable standards; label anything else as non-blocking and do not request changes for it."
	// disputeRule is sent to the reviewer only when the handoff disputes a
	// finding, so a review without a dispute pays nothing for it.
	disputeRule = `For each line starting with "DISPUTE:", weigh its reasoning and evidence: withdraw the finding and say so in your summary if the dispute holds, or keep it with your justification and evidence. ` + selfCheckRule
	// selfCheckRule asks either agent to settle a disagreement from evidence
	// before keeping its position. Knowledge is pulled on demand, never in bulk.
	selfCheckRule = "Before you keep a disputed technical position, check the relevant acceptance criteria, the engineering knowledge that applies " +
		"(open only the on-demand documents relevant to the finding; do not reread what is already in your context), the implementation and the available evidence. " +
		"Correct your own position when the evidence supports it; if the disagreement remains, state the remaining conflict with references to the criteria, standards or evidence."
)

// unchangedReviewNote tells the reviewer that the content it rejected comes
// back unchanged, so the handoff is what to judge.
const unchangedReviewNote = "\n\nThe content is unchanged since your last request for changes: judge the assignee's new handoff first, " +
	"including any dispute and any new verification evidence it cites. Raise no requirement beyond the acceptance criteria and the applicable standards."

// maxVerificationFollowUps bounds how often one review is sent back for
// incomplete verification.
const maxVerificationFollowUps = 1

// verificationFollowUpPrompt names each criterion that was not established and
// the exact reason, so the reviewer fixes only that. The reason follows how the
// criterion is established, not a generic "run the check" for every kind.
func verificationFollowUpPrompt(acceptance string, results []CriterionResult) string {
	criteria := criteriaOf(acceptance)
	var b strings.Builder
	b.WriteString("Your approval did not establish every acceptance criterion, so it cannot be accepted yet. ")
	b.WriteString("Criteria that are not established:\n")
	for i, r := range results {
		if satisfied(r.Status) || r.Status == "BLOCKED" && r.Blocker == BlockerOwner {
			continue // the Director's own criteria are never sent back
		}
		text := ""
		if i < len(criteria) {
			text = criteria[i]
		}
		fmt.Fprintf(&b, "- %s (%s): %s\n", r.ID, r.Status, followUpReason(criterionSpecOf(text), r))
	}
	b.WriteString("Fix only the criteria listed; run any check yourself in this turn, one command per tool call. Retain evidence for previously passed criteria; submit the complete verification as a JSON array of criterion id, status, evidence and, where a command applies, one exact command in submit_review.verification. If a criterion truly fails, use CHANGES_REQUESTED instead. If its evidence is outside your access, mark it BLOCKED with OWNER_VERIFICATION and keep your verdict; do not search for it.")
	return b.String()
}

// followUpReason says why one criterion was not established and what would
// establish it.
func followUpReason(spec criterionSpec, r CriterionResult) string {
	command := strings.TrimSpace(r.Command)
	switch {
	case strings.HasPrefix(r.Evidence, r.ID+" is not an acceptance criterion"):
		return "this id is not an acceptance criterion of this issue; report only the issue's criteria, numbered as given"
	case !criterionID.MatchString(r.ID):
		return "an additional check you reported did not pass; fix your verification or request changes"
	case strings.ContainsAny(r.Command, ";|&\n"):
		return "its command field holds several commands; give one entry per command, repeating the id, each with exactly one command"
	case r.Status == "FAILED" || r.Status == "BLOCKED":
		return "you reported it " + strings.ToLower(r.Status) + "; if the change is at fault request changes, otherwise say what stopped you with a blocker class"
	case command == "" && spec.needsObservedCommand():
		return "it is established by a check you run: run it in this turn and cite the one exact command"
	case command != "" && isVerificationCommand(command):
		return "the cited command was not observed to succeed in this turn; run it again now and cite it exactly as you ran it"
	case strings.TrimSpace(r.Evidence) == "":
		return "no evidence was recorded; state what you inspected, or run the check it asks for and cite the one exact command"
	}
	return "it was not established; state what you inspected and what you found"
}

func verdictPrompt() string {
	return `You have not recorded a verdict. Finish your review and call submit_review with "APPROVED" or "CHANGES_REQUESTED", a summary and your verification.`
}

// respondPrompt answers a Director message. After a handoff, an answer that
// changes the code has to be reviewed again; resubmit is the submit step for
// that case, and without it a separate reminder turn is needed to ask for it.
func respondPrompt(resubmit string) string {
	prompt := `The Director sent you a message; it is in your context. Handle the request within your duty and the runtime rules, and reply with send_message to "human".`
	if resubmit == "" {
		return prompt
	}
	return prompt + "\nIf answering changes files in your worktree, the change is reviewed again, so also hand it off: " + resubmit
}
