package workflow

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"

	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
)

// prepare verifies both agents can run, creates the worktree they share for
// every linked repository and records the objective.
func (s *Service) prepare(ctx context.Context, e *execution) error {
	logger := s.log.WithName("Service.prepare").WithValues("issue_id", e.request.IssueID)
	members := []*participant{&e.assignee, &e.reviewer}
	dirs := make([]string, 0, len(e.request.Repositories))
	for _, r := range e.request.Repositories {
		dirs = append(dirs, r.Path)
	}

	if err := s.progress(e, workflowapi.PhasePreparing, "Verifying native harness logins"); err != nil {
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
	if err := s.progress(e, workflowapi.PhasePreparing, "Loading engineering knowledge"); err != nil {
		return err
	}
	snapshots := make(map[runtimemodel.Duty]runtimeapi.ExecutionContextPreview, len(members))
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
			preview := runtimeapi.ExecutionContextSource{
				Profile:            p.profile,
				Project:            e.projectSnapshot,
				RepositoryDirs:     dirs,
				Task:               e.request.Title + " " + e.request.Description,
				Phase:              initialPurpose(p),
				KnowledgeDirectory: knowledgeDir,
			}
			snap, err := s.contextBuilder.BuildExecutionContext(ctx, preview)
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
	e.contextSnapshots, e.snapshotsUnsaved = snapshots, true
	s.mu.Unlock()
	s.endStep(e, build, buildParent, nil)

	if err := s.progress(e, workflowapi.PhasePreparing, "Binding execution worktrees"); err != nil {
		return err
	}
	bind, bindParent := s.startStep(e, "WORKSPACE", "workspace.bind", map[string]string{"repository_count": strconv.Itoa(len(e.request.Repositories))})
	bound := len(e.checkouts)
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

	input := runtimeapi.ObjectiveInput{ExecutionUID: e.uid}
	for _, p := range members {
		participant := runtimeapi.ParticipantInput{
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
			Workdir:       e.checkouts[0].Dir,
		}
		input.Participants = append(input.Participants, participant)
	}
	objective, err := s.runtime.CreateObjective(ctx, input)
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
// only logged. bound is how many checkouts the execution already held.
func (s *Service) discardUnusedWorktrees(ctx context.Context, e *execution, bound int) {
	logger := s.log.WithName("Service.discardUnusedWorktrees").WithValues("issue_id", e.request.IssueID)
	// The caller's context may be the reason preparation failed.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	s.worktreeMu.Lock()
	defer s.worktreeMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := 0
	for len(e.checkouts) > bound {
		last := e.checkouts[len(e.checkouts)-1]
		if last.Dir == last.Repository.Path {
			break // the Director's own checkout is never removed
		}
		if err := workspace.Discard(ctx, last); err != nil {
			logger.Error(err, "workspace.Discard", "repository", last.Repository.Name)
			s.recordLocked(e, "lifecycle", "Runtime", "Kept the worktree of "+last.Repository.Name+" because it could not be removed safely")
			break
		}
		e.checkouts = e.checkouts[:len(e.checkouts)-1]
		removed++
		if index := len(e.checkouts); index < len(e.view.Repositories) {
			state := &e.view.Repositories[index]
			state.AssigneeDir, state.BaseCommit = "", ""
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
	for i, repository := range e.request.Repositories {
		if i < len(e.checkouts) {
			if err := e.checkouts[i].VerifyBinding(ctx); err != nil {
				return fmt.Errorf("%w: %w", erp.IssueWorkspaceChanged, err)
			}
			continue
		}
		var (
			checkout workspace.Checkout
			err      error
		)
		if e.request.WorkspacePolicy == workmodel.Current {
			checkout, err = workspace.BindCurrent(ctx, repository)
			if errors.Is(err, workspace.ErrDirty) {
				err = fmt.Errorf("%w: %w", erp.IssueWorkspaceDirty, err)
			}
		} else {
			checkout, err = workspace.Create(ctx, repository, "ae-"+label)
		}
		if err != nil {
			logger.Error(err, "workspace.Create", "repository", repository.Name)
			return err
		}
		s.mu.Lock()
		e.checkouts = append(e.checkouts, checkout)
		state := &e.view.Repositories[i]
		state.BaseCommit, state.AssigneeDir = checkout.Base, checkout.Dir
		err = s.persistLocked(e)
		s.mu.Unlock()
		if err != nil {
			return err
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
		message, err := s.mailbox.PostIssueMessage(ctx, objectiveID, to, comment.Body, comment.ID,
			collmodel.MessageBinding{IssueUID: e.request.IssueID, Attempt: cmp.Or(comment.Attempt, attempt)})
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
