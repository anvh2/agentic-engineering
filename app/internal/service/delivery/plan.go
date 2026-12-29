package delivery

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	api "github.com/anvh2/agentic-engineering/app/api/delivery"
	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const maxSubject = 120

var slugSeparators = regexp.MustCompile(`[^a-z0-9]+`)

var policies = []models.DeliveryPolicy{
	models.DeliveryPolicyKeepIsolated,
	models.DeliveryPolicyExportPatches,
	models.DeliveryPolicyLocalCommits,
	models.DeliveryPolicyPullRequests,
}

type plan struct {
	Policy       models.DeliveryPolicy `json:"policy"`
	Subject      string                `json:"subject"`
	Repositories []plannedRepository   `json:"repositories"`
}

type plannedRepository struct {
	exemodels.DeliveryHandoffRepository
	TargetBranch   string
	DeliveryBranch string
}

func remotePolicy(policy models.DeliveryPolicy) bool {
	return policy == models.DeliveryPolicyPullRequests
}

func slug(value string, limit int) string {
	value = strings.Trim(slugSeparators.ReplaceAllString(strings.ToLower(value), "-"), "-")
	if len(value) > limit {
		value = strings.TrimRight(value[:limit], "-")
	}
	return value
}

func deliveryBranch(issueKey string, attempt int, name string) string {
	key := slug(issueKey, 30)
	if key == "" {
		key = "issue"
	}
	repository := slug(name, 40)
	if repository == "" {
		repository = "repository"
	}
	return fmt.Sprintf("delivery/%s-a%d-%s", key, attempt, repository)
}

func subject(handoff exemodels.DeliveryHandoff) string {
	title := strings.TrimSpace(handoff.Title)
	if len(title) > maxSubject {
		title = strings.ToValidUTF8(title[:maxSubject], "")
	}
	return strings.TrimSpace(handoff.IssueKey + ": " + title)
}

func (p plan) revision() (string, error) {
	data, err := json.Marshal(p)
	if err != nil {
		return "", fmt.Errorf("encode delivery plan: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func checkRepositories(changed []exemodels.DeliveryHandoffRepository, linked []models.Repository) error {
	seen := make(map[int64]bool, len(changed))
	for _, repository := range changed {
		if repository.RepositoryID == 0 || repository.Path == "" || seen[repository.RepositoryID] {
			return fmt.Errorf("repositories need unique ids and paths")
		}
		if !slices.ContainsFunc(linked, func(r models.Repository) bool { return r.ID == repository.RepositoryID }) {
			return fmt.Errorf("repository %s is not linked to the project", repository.Name)
		}
		seen[repository.RepositoryID] = true
	}
	return nil
}

func (s *service) build(ctx context.Context, handoff exemodels.DeliveryHandoff) (plan, string, []string, error) {
	logger := s.log.WithName("Delivery.build").WithValues("issue_id", handoff.IssueID)
	var blockers []string
	if !slices.Contains(policies, handoff.Policy) {
		return plan{}, "", nil, erp.DeliveryInvalid
	}
	project, err := s.store.Project(ctx, handoff.ProjectID)
	if errors.Is(err, store.ErrMissing) {
		return plan{}, "", nil, erp.DeliveryInvalid
	}
	if err != nil {
		logger.Error(err, "Store.Project", "project_id", handoff.ProjectID)
		return plan{}, "", nil, erp.Internal
	}
	if err := checkRepositories(handoff.Repositories, project.Repositories); err != nil {
		logger.Error(err, "checkRepositories")
		return plan{}, "", nil, errors.Join(erp.DeliveryInvalid, err)
	}
	built := plan{Policy: handoff.Policy, Subject: subject(handoff)}
	for _, changed := range handoff.Repositories {
		target, err := handoff.BaseBranch, error(nil)
		if target == "" {
			target = changed.StartBranch
		}
		if target == "" {
			target, err = s.git.TargetBranch(ctx, changed.Path)
		}
		if err != nil {
			logger.V(1).Info("the target branch is unknown", "repository", changed.Name, "reason", err.Error())
		}
		if err != nil && remotePolicy(handoff.Policy) {
			blockers = append(blockers, changed.Name+": the target branch is unknown. Check out a branch or set the remote's default branch.")
		}
		built.Repositories = append(built.Repositories, plannedRepository{
			DeliveryHandoffRepository: changed,
			TargetBranch:              target,
			DeliveryBranch:            deliveryBranch(handoff.IssueKey, handoff.AttemptNumber, changed.Name),
		})
		if handoff.Policy == models.DeliveryPolicyKeepIsolated {
			continue
		}
		blockers = append(blockers, s.integrityBlockers(ctx, changed)...)
		if remotePolicy(handoff.Policy) && handoff.BaseBranch == "" && target != "" {
			blockers = append(blockers, s.baseBlockers(ctx, changed, target)...)
		}
		if remotePolicy(handoff.Policy) && target != "" {
			blockers = append(blockers, s.remoteBlockers(ctx, changed, target)...)
		}
	}
	slices.SortFunc(built.Repositories, func(a, b plannedRepository) int { return strings.Compare(a.Path, b.Path) })
	revision, err := built.revision()
	if err != nil {
		logger.Error(err, "plan.revision")
		return plan{}, "", nil, erp.Internal
	}
	return built, revision, blockers, nil
}

func (s *service) integrityBlockers(ctx context.Context, changed exemodels.DeliveryHandoffRepository) []string {
	logger := s.log.WithName("Delivery.integrityBlockers").WithValues("repository", changed.Name)
	_, err := s.git.VerifySnapshot(ctx, changed.Path, reviewed(changed.BaseCommit, changed.SnapshotCommit, changed.PatchChecksum))
	if errors.Is(err, workspace.ErrSnapshotChanged) {
		return []string{changed.Name + ": the reviewed snapshot changed. The change needs a new review."}
	}
	if err != nil {
		logger.Error(err, "Git.VerifySnapshot")
		return []string{changed.Name + ": the reviewed snapshot could not be verified."}
	}
	return nil
}

// baseBlockers stops a pull request whose target does not hold the commit the
// issue started from. The target is the branch the worktree started from when
// that is known; an older issue, or one started on a detached checkout, falls
// back to the canonical checkout's current branch, which may have switched
// while the issue ran. A pull request would then carry every commit of the
// other branch.
func (s *service) baseBlockers(ctx context.Context, changed exemodels.DeliveryHandoffRepository, target string) []string {
	contains, err := s.git.Contains(ctx, changed.Path, changed.BaseCommit, target)
	if err != nil {
		s.log.WithName("Delivery.baseBlockers").Error(err, "Git.Contains", "repository", changed.Name)
		return []string{changed.Name + ": could not check that " + target + " holds the commit the issue started from."}
	}
	if contains {
		return nil
	}
	return []string{changed.Name + ": the target branch " + target + " does not hold the commit the issue started from. " +
		"Check out the branch the issue started from, or deliver as Local commits or Export patches."}
}

func (s *service) remoteBlockers(ctx context.Context, changed exemodels.DeliveryHandoffRepository, target string) []string {
	logger := s.log.WithName("Delivery.remoteBlockers").WithValues("repository", changed.Name)
	origin, err := s.git.ResolveRemote(ctx, changed.Path, target)
	if err != nil {
		logger.Error(err, "Git.ResolveRemote")
		return []string{changed.Name + ": no Git remote is configured for the target branch."}
	}
	if _, err := remote.ParseRepository(origin.URL); err != nil {
		logger.V(1).Info("the remote is not supported")
		return []string{changed.Name + ": the remote is not a supported GitHub repository."}
	}
	return nil
}

func reviewed(base, snapshot, patchSHA256 string) workspace.Reviewed {
	return workspace.Reviewed{Base: base, Snapshot: snapshot, PatchSHA256: patchSHA256}
}

func (s *service) Preview(ctx context.Context, handoff exemodels.DeliveryHandoff) (api.PlanView, error) {
	built, revision, blockers, err := s.build(ctx, handoff)
	if err != nil {
		return api.PlanView{}, err
	}
	view := api.PlanView{
		Revision:     revision,
		Policy:       built.Policy,
		Repositories: make([]api.PlanRepository, 0, len(built.Repositories)),
		Blockers:     append([]string{}, blockers...),
	}
	for _, repository := range built.Repositories {
		view.Repositories = append(view.Repositories, api.PlanRepository{
			Path:           repository.Path,
			TargetBranch:   repository.TargetBranch,
			DeliveryBranch: repository.DeliveryBranch,
		})
	}
	return view, nil
}

func (s *service) Prepare(ctx context.Context, handoff exemodels.DeliveryHandoff) error {
	logger := s.log.WithName("Delivery.Prepare").WithValues("issue_id", handoff.IssueID)
	built, revision, blockers, err := s.build(ctx, handoff)
	if err != nil {
		return err
	}
	if len(blockers) > 0 {
		logger.Info("the delivery is blocked", "blockers", strings.Join(blockers, " "))
		return errors.Join(erp.DeliveryInvalid, errors.New(strings.Join(blockers, " ")))
	}
	if handoff.PlanRevision == "" || handoff.PlanRevision != revision {
		return erp.DeliveryPlanChanged
	}
	if remotePolicy(handoff.Policy) && !handoff.RemoteAuthorized {
		return erp.DeliveryNotAuthorized
	}
	planned := api.Delivery{Delivery: models.Delivery{
		AttemptID:        handoff.AttemptID,
		Policy:           handoff.Policy,
		RemoteAuthorized: remotePolicy(handoff.Policy),
		PlanRevision:     revision,
		Subject:          built.Subject,
	}}
	for _, repository := range built.Repositories {
		planned.Repositories = append(planned.Repositories, models.DeliveryRepository{
			RepositoryID:   repository.RepositoryID,
			Path:           repository.Path,
			BaseCommit:     repository.BaseCommit,
			SnapshotCommit: repository.SnapshotCommit,
			PatchChecksum:  repository.PatchChecksum,
			TargetBranch:   repository.TargetBranch,
			DeliveryBranch: repository.DeliveryBranch,
		})
	}
	if err := s.store.SaveDeliveryPlan(ctx, planned); err != nil {
		logger.Error(err, "Store.SaveDeliveryPlan", "attempt_id", handoff.AttemptID)
		return erp.DeliveryFailed
	}
	return nil
}

func (s *service) patchPath(deliveryID int64, repository models.DeliveryRepository) string {
	name := slug(filepath.Base(repository.Path), 40)
	if name == "" {
		name = "repository"
	}
	file := name + "-" + repository.SnapshotCommit[:min(12, len(repository.SnapshotCommit))] + ".patch"
	return filepath.Join(s.patchDir, "deliveries", fmt.Sprint(deliveryID), file)
}
