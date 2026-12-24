package workflow

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/discovery"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/harness"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/environment"
)

var labelPattern = regexp.MustCompile(`[^a-z0-9]+`)

func (s *service) knowledgeDir(e *execution, duty models.Duty) string {
	return filepath.Join(s.evidenceDir, "knowledge", strconv.FormatInt(e.row.ID, 10), string(duty))
}

func (s *service) releaseKnowledge(executionID int64) error {
	return os.RemoveAll(filepath.Join(s.evidenceDir, "knowledge", strconv.FormatInt(executionID, 10)))
}

func (s *service) contextSource(e *execution, m *member, phase string, manifestFirst bool) exemodels.ContextSource {
	project := e.project
	dirs := make([]string, 0, len(e.project.Repositories))
	for _, r := range e.project.Repositories {
		dirs = append(dirs, r.LocalPath)
	}
	if len(e.checkouts) > 0 {
		dirs = dirs[:0]
		for _, c := range e.checkouts {
			dirs = append(dirs, c.Dir)
		}
	}
	return exemodels.ContextSource{
		Agent:              m.agent,
		Task:               e.row.Metadata.Request.Title + " " + e.row.Metadata.Request.Description,
		Phase:              phase,
		Project:            &project,
		RepositoryDirs:     dirs,
		KnowledgeDirectory: s.knowledgeDir(e, m.duty),
		ManifestFirst:      manifestFirst,
	}
}

func (s *service) manifestFirst(ctx context.Context) bool {
	settings, err := s.desktopSettings(ctx)
	return err != nil || settings.KnowledgeLoading != models.KnowledgeLoadingFullBootstrap
}

func (s *service) progress(e *execution, phase models.ExecutionPhase, detail string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.row.Phase == models.ExecutionPhaseStopping {
		return context.Canceled
	}
	e.transition(phase, detail)
	return s.persistLocked(e)
}

func (s *service) prepare(ctx context.Context, e *execution) error {
	logger := s.log.WithName("Workflow.prepare").WithValues("issue_id", e.row.IssueID)
	if err := s.progress(e, models.ExecutionPhasePreparing, "Verifying native harness logins"); err != nil {
		return err
	}
	dispatch, dispatchParent := s.startStep(e, "DISPATCH", "agent.dispatch", nil)
	for _, m := range e.members() {
		_, resolved, err := s.harness(ctx, m.agent.Harness, m.agent.Model)
		if err != nil {
			logger.Error(err, "Harness", "harness", m.agent.Harness)
			s.endStep(e, dispatch, dispatchParent, err)
			return fmt.Errorf("%s: %w", m.agent.Name, err)
		}
		m.model = resolved
	}
	s.endStep(e, dispatch, dispatchParent, nil)

	if err := s.progress(e, models.ExecutionPhasePreparing, "Loading engineering knowledge"); err != nil {
		return err
	}
	previews := make(map[models.Duty]exemodels.ContextPreview, 2)
	manifestFirst := s.manifestFirst(ctx)
	build, buildParent := s.startStep(e, "CONTEXT", "context.build", nil)
	for _, m := range e.members() {
		preview, err := s.builder.Build(ctx, s.contextSource(e, m, initialPurpose(m.duty), manifestFirst))
		if err != nil {
			logger.Error(err, "ContextBuilder.Build", "agent_id", m.agent.ID)
			s.endStep(e, build, buildParent, err)
			return fmt.Errorf("%w: %s: %w", erp.KnowledgeFailed, m.agent.Name, err)
		}
		if preview.KnowledgeProblem != nil {
			logger.Error(preview.KnowledgeProblem, "Knowledge", "agent_id", m.agent.ID)
			s.endStep(e, build, buildParent, preview.KnowledgeProblem)
			return fmt.Errorf("%w: %s: %w", erp.KnowledgeFailed, m.agent.Name, preview.KnowledgeProblem)
		}
		previews[m.duty] = preview
		s.traceAgentContext(e, build, m, preview)
	}
	s.endStep(e, build, buildParent, nil)

	if err := s.progress(e, models.ExecutionPhasePreparing, "Binding execution worktrees"); err != nil {
		return err
	}
	bind, bindParent := s.startStep(e, "WORKSPACE", "workspace.bind", map[string]string{"repository_count": strconv.Itoa(len(e.row.Metadata.Repositories))})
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
	if err := s.saveParticipants(ctx, e, previews); err != nil {
		return err
	}
	return s.takeOver(ctx, e)
}

func (s *service) saveParticipants(ctx context.Context, e *execution, previews map[models.Duty]exemodels.ContextPreview) error {
	logger := s.log.WithName("Workflow.saveParticipants")
	rows := make([]models.ExecutionParticipant, 0, 2)
	for _, m := range e.members() {
		preview := previews[m.duty]
		row := models.ExecutionParticipant{
			ExecutionID: e.row.ID,
			AgentID:     m.agent.ID,
			Username:    m.agent.Username,
			Harness:     m.agent.Harness,
			Duty:        m.duty,
			Workdir:     e.checkouts[0].Dir,
			Metadata: models.ParticipantMetadata{
				AgentName:   m.agent.Name,
				Role:        m.agent.Role.Name,
				Model:       m.model,
				ContextText: instructions(e, m, preview),
				Context: models.ParticipantContext{
					KnowledgeVersion:   preview.KnowledgeVersion,
					KnowledgeIndex:     preview.KnowledgeIndex,
					LoadedDocuments:    preview.LoadedDocuments,
					AvailableDocuments: preview.AvailableDocuments,
					RoleBytes:          len(preview.RoleInstructions),
					KnowledgeBytes:     len(preview.BootstrapContent),
					BuiltAt:            time.Now().UTC(),
				},
			},
		}
		held, err := s.heldBootstrap(ctx, e, m)
		if err != nil {
			return err
		}
		if held != nil {
			row.Metadata.ContextText, row.Metadata.Context = held.ContextText, held.Context
		}
		rows = append(rows, row)
	}
	if err := s.store.SaveParticipants(ctx, rows); err != nil {
		logger.Error(err, "Store.SaveParticipants", "execution_id", e.row.ID)
		return fmt.Errorf("save execution participants: %w", err)
	}
	saved, err := s.store.Participants(ctx, e.row.ID)
	if err != nil {
		logger.Error(err, "Store.Participants", "execution_id", e.row.ID)
		return fmt.Errorf("read execution participants: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range e.members() {
		for _, p := range saved {
			if p.Duty == m.duty {
				m.row = p
			}
		}
	}
	e.row.Metadata.Detail = "Prepared worktrees"
	return s.persistLocked(e)
}

func initialPurpose(duty models.Duty) string {
	if duty == models.DutyReviewer {
		return purposeReview
	}
	return purposeImplement
}

func (s *service) createWorktrees(ctx context.Context, e *execution) error {
	logger := s.log.WithName("Workflow.createWorktrees").WithValues("issue_id", e.row.IssueID)
	s.worktreeMu.Lock()
	defer s.worktreeMu.Unlock()
	label := strings.Trim(labelPattern.ReplaceAllString(strings.ToLower(e.issue.Key), "-"), "-")
	if label == "" || len(label) > 24 {
		label = "issue"
	}
	for i, state := range e.row.Metadata.Repositories {
		if i < len(e.checkouts) {
			if err := e.checkouts[i].VerifyBinding(ctx); err != nil {
				return fmt.Errorf("%w: %w", erp.IssueWorkspaceChanged, err)
			}
			continue
		}
		repository := s.repositoryOf(e, state.RepositoryID)
		var (
			checkout workspace.Checkout
			err      error
		)
		if e.row.Metadata.Request.WorkspacePolicy == models.WorkspacePolicyCurrent {
			checkout, err = workspace.BindCurrent(ctx, repository)
			if errors.Is(err, workspace.ErrDirty) {
				err = fmt.Errorf("%w: %w", erp.IssueWorkspaceDirty, err)
			}
		} else {
			repository.BaseBranch = e.row.Metadata.Request.BaseBranch
			checkout, err = workspace.Create(ctx, repository, "ae-"+label)
			if errors.Is(err, workspace.ErrBaseMissing) {
				err = fmt.Errorf("%w: %w", erp.IssueBaseBranchMissing, err)
			}
			if err == nil {
				// A fresh worktree has no node_modules; reuse the checkout's
				// installed tree where the npm lockfile is the same.
				if seeded := workspace.SeedDependencies(ctx, repository.Path, checkout.Dir); len(seeded) > 0 {
					logger.Info("seeded node_modules from the checkout", "repository", repository.Name, "folders", seeded)
				}
				if repository.BaseBranch == "" {
					s.noteUncommitted(ctx, e, repository, checkout.Base)
				}
				s.noteTestRunners(ctx, e, repository)
			}
		}
		if err != nil {
			logger.Error(err, "workspace.Create", "repository", repository.Name)
			return err
		}
		s.mu.Lock()
		e.checkouts = append(e.checkouts, checkout)
		e.row.Metadata.Repositories[i].Base, e.row.Metadata.Repositories[i].Dir = checkout.Base, checkout.Dir
		e.row.Metadata.Repositories[i].GitDir, e.row.Metadata.Repositories[i].Branch = checkout.GitDir, checkout.Branch
		e.row.Metadata.Repositories[i].StartBranch = checkout.StartBranch
		err = s.persistLocked(e)
		s.mu.Unlock()
		if err != nil {
			return err
		}
	}
	if err := workspace.LinkSiblings(e.checkouts); err != nil {
		logger.Error(err, "workspace.LinkSiblings")
	}
	return nil
}

func (s *service) repositoryOf(e *execution, id int64) workspace.Repository {
	for _, r := range e.project.Repositories {
		if r.ID == id {
			path, err := workspace.Resolve(context.Background(), r.LocalPath)
			if err != nil {
				path = r.LocalPath
			}
			name := r.Name
			if strings.TrimSpace(name) == "" {
				name = filepath.Base(path)
			}
			return workspace.Repository{ID: r.ID, Name: name, Path: path}
		}
	}
	return workspace.Repository{ID: id}
}

func (s *service) discardUnusedWorktrees(ctx context.Context, e *execution, bound int) {
	logger := s.log.WithName("Workflow.discardUnusedWorktrees").WithValues("issue_id", e.row.IssueID)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	s.worktreeMu.Lock()
	defer s.worktreeMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(e.checkouts) > bound {
		last := e.checkouts[len(e.checkouts)-1]
		if last.Dir == last.Repository.Path {
			break
		}
		if err := workspace.Discard(ctx, last); err != nil {
			logger.Error(err, "workspace.Discard", "repository", last.Repository.Name)
			s.notice(ctx, e, "kept-worktree", "Kept the worktree of "+last.Repository.Name+" because it could not be removed safely")
			break
		}
		index := len(e.checkouts) - 1
		e.checkouts = e.checkouts[:index]
		e.row.Metadata.Repositories[index] = models.ExecutionRepository{RepositoryID: e.row.Metadata.Repositories[index].RepositoryID}
	}
}

func (s *service) preflightTools(ctx context.Context, e *execution) error {
	searchPath := agent.ResolvedPATH()
	if e.row.Metadata.Project != nil {
		notes, err := environment.CheckProjectTools(e.row.Metadata.Project.Tools, searchPath)
		for _, note := range notes {
			s.notice(ctx, e, "preflight", note)
		}
		if err != nil {
			return err
		}
	}
	for _, m := range e.members() {
		if err := s.preflightMember(ctx, e, m); err != nil {
			return err
		}
	}
	return nil
}

func (s *service) preflightMember(ctx context.Context, e *execution, m *member) error {
	product := agent.Kind(m.agent.Harness).Label()
	label := fmt.Sprintf("%s (%s, %s)", m.agent.Name, m.agent.Role.Name, product)
	if err := harness.ValidateEffort(m.agent.Harness, m.agent.Effort); err != nil {
		failure := exemodels.NewPreflightError(nil, exemodels.CodeUnsupportedEffort, "agent.effort", "a reasoning effort "+product+" accepts", "",
			err.Error(), "Change the agent's reasoning effort in Team, or clear it to use the native default, then retry.")
		failure.Agent = exemodels.Sanitize(label)
		return failure
	}
	kind := harnessKind(m.agent.Harness)
	launch, err := s.launcher.Config(ctx, m.agent, kind, models.NativeProfileNative)
	if err != nil {
		return err
	}
	if len(launch.UnenforcedSkills) > 0 {
		// A saved exclusion is the Owner's choice, so a harness that cannot
		// enforce it says so on the issue before any turn runs.
		s.notice(ctx, e, "preflight", fmt.Sprintf("%s: %d saved skill exclusion(s) are not applied because %s cannot enforce them: %s. Settings can make saved exclusions required.", label, len(launch.UnenforcedSkills), product, strings.Join(launch.UnenforcedSkills, ", ")))
	}
	searchPath, probeErr := agent.HarnessSearchPath(ctx, kind, s.probe)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if probeErr != nil {
		failure := exemodels.NewPreflightError(nil, exemodels.CodeHarnessPathUnknown, "harness.path", "a verified tool search path for "+product, "",
			"the "+product+" harness PATH could not be probed: "+probeErr.Error(),
			"Fix the login shell so it starts cleanly, or retry; the application PATH is not accepted as evidence for this harness.")
		failure.Agent = exemodels.Sanitize(label)
		return failure
	}
	for _, checkout := range e.checkouts {
		err := environment.Check(ctx, checkout.Dir, searchPath, s.probe)
		if failure := exemodels.AsPreflightError(err); failure != nil {
			if failure.Repository == "" {
				failure.Repository = exemodels.Sanitize(checkout.Repository.Name)
			}
			failure.Agent = exemodels.Sanitize(label)
		}
		if err != nil {
			return err
		}
		home, _ := os.UserHomeDir()
		warnings := append(environment.Warnings(checkout.Dir, searchPath), environment.InstructionWarnings(checkout.Dir, home)...)
		if len(warnings) > 0 {
			s.notice(ctx, e, "preflight", label+": "+checkout.Repository.Name+": "+strings.Join(warnings, "; "))
		}
	}
	m.searchPath = searchPath
	return nil
}

func harnessKind(harness models.Harness) agent.Kind {
	if harness == models.HarnessCodex {
		return agent.Codex
	}
	return agent.Claude
}

func modelRejection(err error) string {
	var unavailable *discovery.ModelUnavailableError
	if errors.As(err, &unavailable) {
		return unavailable.Error()
	}
	return ""
}

const inheritedNotice = "[The Director wrote this during an earlier attempt of this same work, whose changes are in your worktrees.]\n"

const carriedNotice = "[Carried over: the Director wrote this before a fresh start, about earlier work that is not in this workspace. " +
	"Apply it only where it still fits the task; it does not replace the task.]\n"

func (s *service) deliverQueued(ctx context.Context, e *execution) error {
	logger := s.log.WithName("Workflow.deliverQueued").WithValues("issue_id", e.row.IssueID)
	issue, err := s.store.Issue(ctx, e.row.IssueID)
	if err != nil {
		logger.Error(err, "Store.Issue")
		return fmt.Errorf("read Director comments: %w", err)
	}
	for {
		s.mu.Lock()
		if len(e.row.Metadata.QueuedComments) == 0 {
			s.mu.Unlock()
			return nil
		}
		queued := e.row.Metadata.QueuedComments[0]
		s.mu.Unlock()
		var comment models.IssueComment
		for _, c := range issue.Comments {
			if c.ID == queued.CommentID {
				comment = c
			}
		}
		targets := e.mentioned(comment.Content)
		if queued.Typed {
			targets = e.membersByAgent(queued.AgentIDs)
		}
		if err := s.post(ctx, e, targets, comment.Content, commentKey(comment)); err != nil {
			return err
		}
		s.mu.Lock()
		e.row.Metadata.QueuedComments = e.row.Metadata.QueuedComments[1:]
		err := s.persistLocked(e)
		s.mu.Unlock()
		if err != nil {
			return err
		}
	}
}

func commentKey(comment models.IssueComment) string {
	if comment.Key != nil {
		return *comment.Key
	}
	return "comment-" + strconv.FormatInt(comment.ID, 10)
}

// noteUncommitted tells the Director when the canonical checkout has changes
// that were never committed: the isolated worktree starts from the last
// commit, so the agent does not see them.
func (s *service) noteUncommitted(ctx context.Context, e *execution, repository workspace.Repository, base string) {
	files, err := workspace.Uncommitted(ctx, repository.Path)
	if err != nil {
		s.log.WithName("Workflow.noteUncommitted").Error(err, "workspace.Uncommitted", "repository", repository.Name)
		return
	}
	if len(files) == 0 {
		return
	}
	shown := files[:min(3, len(files))]
	more := ""
	if len(files) > len(shown) {
		more = fmt.Sprintf(" and %d more", len(files)-len(shown))
	}
	s.notice(ctx, e, "uncommitted-canonical", fmt.Sprintf(
		"%s has uncommitted changes in its own checkout (%s%s). The issue worktree starts from commit %s and does not include them; commit them first if the agent needs them.",
		repository.Name, strings.Join(shown, ", "), more, base[:min(12, len(base))]))
}

// noteTestRunners tells the Director when a test runner in the canonical
// checkout would also collect the issue worktree's tests (QA-018): Jest and
// Vitest do not skip .worktrees/ by default.
func (s *service) noteTestRunners(ctx context.Context, e *execution, repository workspace.Repository) {
	for _, runner := range workspace.WorktreeCollectors(repository.Path) {
		s.notice(ctx, e, "worktree-tests-"+strings.ToLower(runner.Name), fmt.Sprintf(
			"%s runs %s. Run in its own checkout while this issue's worktree exists, %s also collects the tests under .worktrees/. To keep them out, %s.",
			repository.Name, runner.Name, runner.Name, runner.Ignore))
	}
}
