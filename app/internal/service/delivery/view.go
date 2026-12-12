package delivery

import (
	"fmt"
	"strconv"

	deliveryapi "github.com/anvh2/agentic-engineering/app/internal/service/delivery/api"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
)

func gateLabel(policy delivery.Policy, kind delivery.GateKind, module, version string) string {
	switch kind {
	case delivery.UpstreamMerge:
		if policy.Remote() {
			return "Upstream pull request merged"
		}
		return "Upstream delivered"
	case delivery.PackagePublished:
		return fmt.Sprintf("%s %s published", module, version)
	default:
		return fmt.Sprintf("%s %s available to this repository", module, version)
	}
}

// pathsOf maps repository keys to checkout paths.
func pathsOf(plan delivery.Plan) map[string]string {
	paths := make(map[string]string, len(plan.Repositories))
	for _, repository := range plan.Repositories {
		paths[repository.ID] = repository.Path
	}
	return paths
}

func stagePaths(plan delivery.Plan) [][]string {
	paths := pathsOf(plan)
	stages := make([][]string, 0, len(plan.Stages))
	for _, stage := range plan.Stages {
		row := make([]string, 0, len(stage))
		for _, id := range stage {
			row = append(row, paths[id])
		}
		stages = append(stages, row)
	}
	return stages
}

func planView(plan delivery.Plan, blockers []string) deliveryapi.PlanView {
	paths := pathsOf(plan)
	view := deliveryapi.PlanView{
		Revision:     plan.Revision,
		Policy:       string(plan.Policy),
		Stages:       stagePaths(plan),
		Repositories: make([]deliveryapi.PlanRepositoryView, 0, len(plan.Repositories)),
		Blockers:     append([]string{}, blockers...),
	}
	for _, repository := range plan.Repositories {
		item := deliveryapi.PlanRepositoryView{
			Path:           repository.Path,
			TargetBranch:   repository.TargetBranch,
			DeliveryBranch: repository.DeliveryBranch,
			Dependencies:   []deliveryapi.GateView{},
		}
		for _, dependency := range plan.Dependencies {
			if dependency.Downstream != repository.ID {
				continue
			}
			for _, kind := range dependency.Kinds {
				status := delivery.GatePending
				if kind.Package() && !plan.Policy.Remote() {
					status = delivery.GateNotRequired
				}
				item.Dependencies = append(item.Dependencies, deliveryapi.GateView{
					Label:        gateLabel(plan.Policy, kind, dependency.Module, dependency.Version),
					Status:       string(status),
					UpstreamPath: paths[dependency.Upstream],
					Kind:         string(kind),
				})
			}
		}
		view.Repositories = append(view.Repositories, item)
	}
	return view
}

func repositoryView(policy delivery.Policy, repository delivery.RepositoryDelivery, name string) deliveryapi.RepositoryView {
	view := deliveryapi.RepositoryView{
		Path:           repository.Path,
		Name:           name,
		Status:         string(repository.Status),
		Stage:          repository.Stage,
		TargetBranch:   repository.TargetBranch,
		Branch:         repository.DeliveryBranch,
		Commit:         repository.DeliveryCommit,
		PatchPath:      repository.PatchPath,
		PRURL:          repository.PullRequest.URL,
		PRHead:         repository.PullRequest.Head,
		MergeAuthorize: repository.MergeAuthorizedHead,
		Dependencies:   make([]deliveryapi.GateView, 0, len(repository.Gates)),
	}
	if repository.PullRequest.Number > 0 {
		view.CI, view.Approvals, view.Protection = repository.CI, repository.Approvals, repository.Protection
	}
	if repository.Status == delivery.Failed || repository.Status == delivery.Blocked {
		view.Blocker = repository.Recovery.Reason
		view.Recovery = &deliveryapi.RecoveryView{
			RetryAllowed: repository.Recovery.RetryAllowed(),
			Reason:       repository.Recovery.Reason,
			NextAction:   repository.Recovery.NextAction,
			Revision:     strconv.Itoa(repository.Recovery.Revision),
		}
	}
	for _, gate := range repository.Gates {
		view.Dependencies = append(view.Dependencies, deliveryapi.GateView{
			Label:        gateLabel(policy, gate.Kind, gate.Module, gate.Version),
			Status:       string(gate.Status),
			UpstreamPath: gate.UpstreamPath,
			Kind:         string(gate.Kind),
		})
	}
	return view
}

func eventView(event delivery.Event) deliveryapi.EventView {
	return deliveryapi.EventView{
		ID:         event.GroupUID + ":" + strconv.FormatInt(event.Seq, 10),
		Text:       event.Summary,
		At:         event.At,
		Repository: event.RepositoryPath,
		Kind:       event.Kind,
		Status:     event.Status,
	}
}

func groupView(group delivery.Group, events []delivery.Event) deliveryapi.GroupView {
	names := make(map[string]string, len(group.Plan.Repositories))
	for _, repository := range group.Plan.Repositories {
		names[repository.Path] = repository.Name
	}
	view := deliveryapi.GroupView{
		ID:               group.UID,
		IssueID:          group.IssueUID,
		Attempt:          group.Attempt,
		Status:           string(group.Status),
		Policy:           string(group.Policy),
		AcceptedAt:       group.AcceptedAt,
		CompletedAt:      group.CompletedAt,
		RemoteAuthorized: group.RemoteAuthorization == delivery.RemotePushAndDraftPR,
		Stages:           stagePaths(group.Plan),
		Repositories:     make([]deliveryapi.RepositoryView, 0, len(group.Repositories)),
		Events:           make([]deliveryapi.EventView, 0, len(events)),
	}
	for _, repository := range group.Repositories {
		view.Repositories = append(view.Repositories, repositoryView(group.Policy, repository, names[repository.Path]))
	}
	for _, event := range events {
		view.Events = append(view.Events, eventView(event))
	}
	return view
}
