package delivery

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	deliveryapi "github.com/anvh2/agentic-engineering/app/internal/service/delivery/api"
	"github.com/google/uuid"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
)

const maxSubject = 120

var slugSeparators = regexp.MustCompile(`[^a-z0-9]+`)

func slug(value string, limit int) string {
	value = strings.Trim(slugSeparators.ReplaceAllString(strings.ToLower(value), "-"), "-")
	if len(value) > limit {
		value = strings.TrimRight(value[:limit], "-")
	}
	return value
}

// deliveryBranch names the dedicated branch of one repository's delivery.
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

func subject(in deliveryapi.PlanInput) string {
	title := strings.TrimSpace(in.Title)
	if len(title) > maxSubject {
		title = strings.ToValidUTF8(title[:maxSubject], "")
	}
	return strings.TrimSpace(in.IssueKey + ": " + title)
}

// build computes the plan of an attempt and the blockers that would make a
// delivery under the policy fail: a changed snapshot, an unknown target
// branch, an unsupported remote. Everything it reads is read-only.
func (s *Service) build(ctx context.Context, in deliveryapi.PlanInput, policy delivery.Policy) (delivery.Plan, []string, error) {
	logger := s.log.WithName("Service.build")
	repositories := make([]delivery.Repository, 0, len(in.Repositories))
	var blockers []string
	for _, changed := range in.Repositories {
		target, err := s.git.TargetBranch(ctx, changed.Path)
		if err != nil {
			logger.V(1).Info("the target branch is unknown", "repository", changed.Name, "reason", err.Error())
		}
		if err != nil && policy.Remote() {
			blockers = append(blockers, changed.Name+": the target branch is unknown. Check out a branch or set the remote's default branch.")
		}
		repository := delivery.Repository{
			ID:             changed.ID,
			Name:           changed.Name,
			Path:           changed.Path,
			BaseCommit:     changed.BaseCommit,
			SnapshotCommit: changed.SnapshotCommit,
			PatchSHA256:    changed.PatchSHA256,
			TargetBranch:   target,
			DeliveryBranch: deliveryBranch(in.IssueKey, in.Attempt, changed.Name),
		}
		repositories = append(repositories, repository)
		if policy == delivery.KeepIsolated {
			continue
		}
		blockers = append(blockers, s.integrityBlockers(ctx, changed)...)
		if policy.Remote() && target != "" {
			blockers = append(blockers, s.remoteBlockers(ctx, changed, target)...)
		}
	}
	plan, err := delivery.BuildPlan(policy, subject(in), repositories, in.Linked, in.Dependencies)
	if err != nil {
		logger.Error(err, "delivery.BuildPlan")
		return delivery.Plan{}, nil, errors.Join(erp.DeliveryInvalid, err)
	}
	return plan, blockers, nil
}

// integrityBlockers verifies that the repository still holds exactly the
// reviewed change.
func (s *Service) integrityBlockers(ctx context.Context, changed deliveryapi.ChangedRepository) []string {
	logger := s.log.WithName("Service.integrityBlockers")
	_, err := s.git.VerifySnapshot(ctx, changed.Path, reviewed(changed.BaseCommit, changed.SnapshotCommit, changed.PatchSHA256))
	if errors.Is(err, workspace.ErrSnapshotChanged) {
		return []string{changed.Name + ": the reviewed snapshot changed. The change needs a new review."}
	}
	if err != nil {
		logger.Error(err, "Git.VerifySnapshot", "repository", changed.Name)
		return []string{changed.Name + ": the reviewed snapshot could not be verified."}
	}
	return nil
}

// remoteBlockers checks that a pull request can be opened for the repository.
func (s *Service) remoteBlockers(ctx context.Context, changed deliveryapi.ChangedRepository, target string) []string {
	logger := s.log.WithName("Service.remoteBlockers")
	origin, err := s.git.ResolveRemote(ctx, changed.Path, target)
	if err != nil {
		logger.Error(err, "Git.ResolveRemote", "repository", changed.Name)
		return []string{changed.Name + ": no Git remote is configured for the target branch."}
	}
	if _, err := remote.ParseRepository(origin.URL); err != nil {
		logger.V(1).Info("the remote is not supported", "repository", changed.Name)
		return []string{changed.Name + ": the remote is not a supported GitHub repository."}
	}
	return nil
}

func reviewed(base, snapshot, patchSHA256 string) workspace.Reviewed {
	return workspace.Reviewed{Base: base, Snapshot: snapshot, PatchSHA256: patchSHA256}
}

// Preview returns the plan the Director reviews before accepting, with every
// blocker that would stop the delivery.
func (s *Service) Preview(ctx context.Context, in deliveryapi.PlanInput, policy delivery.Policy) (deliveryapi.PlanView, error) {
	if !policy.Valid() {
		return deliveryapi.PlanView{}, erp.DeliveryInvalid
	}
	plan, blockers, err := s.build(ctx, in, policy)
	if err != nil {
		return deliveryapi.PlanView{}, err
	}
	return planView(plan, blockers), nil
}

// Prepare stores the reviewed plan of an attempt as a PLANNED group. Nothing
// is delivered until the attempt is recorded as accepted, which activates it
// in the same transaction. It refuses a plan that differs from the one the
// Director reviewed, a remote policy without explicit remote authorization,
// and any blocker.
func (s *Service) Prepare(ctx context.Context, in deliveryapi.PlanInput, choice deliveryapi.Choice) error {
	logger := s.log.WithName("Service.Prepare")
	if !choice.Policy.Valid() {
		return erp.DeliveryInvalid
	}
	plan, blockers, err := s.build(ctx, in, choice.Policy)
	if err != nil {
		return err
	}
	if len(blockers) > 0 {
		logger.Info("the delivery is blocked", "issue", in.IssueKey, "blockers", strings.Join(blockers, " "))
		return errors.Join(erp.DeliveryInvalid, errors.New(strings.Join(blockers, " ")))
	}
	if !plan.Matches(choice.PlanRevision) {
		return erp.DeliveryPlanChanged
	}
	authorization := delivery.RemoteNone
	dependencyConfirmed := ""
	if choice.Policy.Remote() {
		if !choice.RemoteAuthorized {
			return erp.DeliveryNotAuthorized
		}
		if len(plan.Dependencies) > 0 && !choice.DependencyConfirmed {
			return errors.Join(erp.DeliveryInvalid, errors.New("confirm the dependency plan"))
		}
		authorization = delivery.RemotePushAndDraftPR
		if choice.DependencyConfirmed {
			dependencyConfirmed = s.now().UTC().Format("2006-01-02T15:04:05Z")
		}
	}
	group := delivery.Group{
		UID:                   uuid.NewString(),
		IssueUID:              in.IssueUID,
		ProjectID:             in.ProjectID,
		Attempt:               in.Attempt,
		Policy:                choice.Policy,
		PlanRevision:          plan.Revision,
		Plan:                  plan,
		RemoteAuthorization:   authorization,
		DependencyConfirmedAt: dependencyConfirmed,
		Note:                  strings.TrimSpace(choice.Note),
	}
	for _, repository := range plan.Repositories {
		planned := delivery.RepositoryDelivery{
			UID:            uuid.NewString(),
			RepositoryID:   repository.ID,
			Path:           repository.Path,
			Stage:          plan.Stage(repository.ID),
			BaseCommit:     repository.BaseCommit,
			SnapshotCommit: repository.SnapshotCommit,
			PatchSHA256:    repository.PatchSHA256,
			TargetBranch:   repository.TargetBranch,
			DeliveryBranch: repository.DeliveryBranch,
		}
		group.Repositories = append(group.Repositories, planned)
	}
	if err := s.store.SaveDeliveryPlan(ctx, in.IssueUID, in.Attempt, group); err != nil {
		logger.Error(err, "Store.SaveDeliveryPlan", "issue", in.IssueKey)
		return err
	}
	return nil
}

// patchPath is where a repository's patch is exported.
func (s *Service) patchPath(groupUID string, repository delivery.RepositoryDelivery) string {
	name := slug(filepath.Base(repository.Path), 40)
	if name == "" {
		name = "repository"
	}
	return filepath.Join(s.patchDir, "deliveries", groupUID, name+"-"+repository.SnapshotCommit[:min(12, len(repository.SnapshotCommit))]+".patch")
}
