package deliveries

import (
	"fmt"
	"strconv"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
)

// GateView is one dependency gate as the Working UI shows it.
type GateView struct {
	Label        string `json:"label"`
	Status       string `json:"status"`
	UpstreamPath string `json:"upstreamPath"`
	Kind         string `json:"kind"`
}

// PlanRepositoryView is one changed repository of a plan preview.
type PlanRepositoryView struct {
	Path           string     `json:"path"`
	TargetBranch   string     `json:"targetBranch"`
	DeliveryBranch string     `json:"deliveryBranch"`
	Dependencies   []GateView `json:"dependencies"`
}

// PlanView is the plan the Director reviews before accepting. Blockers are the
// reasons a delivery under the policy would fail; acceptance is refused while
// any remain.
type PlanView struct {
	Revision     string               `json:"revision"`
	Policy       string               `json:"policy"`
	Stages       [][]string           `json:"stages"`
	Repositories []PlanRepositoryView `json:"repositories"`
	Blockers     []string             `json:"blockers"`
}

// RecoveryView says whether a failed or blocked repository can be retried.
type RecoveryView struct {
	RetryAllowed bool   `json:"retryAllowed"`
	Reason       string `json:"reason"`
	NextAction   string `json:"nextAction"`
	// Revision names this failure; a retry must send it back.
	Revision string `json:"revision"`
}

// RepositoryView is one repository delivery.
type RepositoryView struct {
	Path           string        `json:"path"`
	Name           string        `json:"name"`
	Status         string        `json:"status"`
	Stage          int           `json:"stage"`
	Recovery       *RecoveryView `json:"recovery,omitempty"`
	TargetBranch   string        `json:"targetBranch"`
	Blocker        string        `json:"blocker,omitempty"`
	Branch         string        `json:"branch"`
	Commit         string        `json:"commit,omitempty"`
	PatchPath      string        `json:"patchPath,omitempty"`
	PRURL          string        `json:"prUrl,omitempty"`
	PRHead         string        `json:"prHead,omitempty"`
	CI             string        `json:"ci,omitempty"`
	Approvals      string        `json:"approvals,omitempty"`
	Protection     string        `json:"protection,omitempty"`
	MergeAuthorize string        `json:"mergeAuthorizedHead,omitempty"`
	Dependencies   []GateView    `json:"dependencies"`
}

// EventView is one entry of the delivery activity timeline.
type EventView struct {
	ID         string `json:"id"`
	Text       string `json:"text"`
	At         string `json:"at"`
	Repository string `json:"repository,omitempty"`
	Kind       string `json:"kind"`
	Status     string `json:"status,omitempty"`
}

// GroupView is the delivery of one accepted attempt.
type GroupView struct {
	ID               string           `json:"id"`
	IssueID          string           `json:"issueId"`
	Attempt          int              `json:"attempt"`
	Status           string           `json:"status"`
	Policy           string           `json:"policy"`
	AcceptedAt       string           `json:"acceptedAt,omitempty"`
	CompletedAt      string           `json:"completedAt,omitempty"`
	RemoteAuthorized bool             `json:"remoteAuthorized"`
	Stages           [][]string       `json:"stages"`
	Repositories     []RepositoryView `json:"repositories"`
	Events           []EventView      `json:"events"`
}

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

func planView(plan delivery.Plan, blockers []string) PlanView {
	paths := pathsOf(plan)
	view := PlanView{
		Revision:     plan.Revision,
		Policy:       string(plan.Policy),
		Stages:       stagePaths(plan),
		Repositories: make([]PlanRepositoryView, 0, len(plan.Repositories)),
		Blockers:     append([]string{}, blockers...),
	}
	for _, repository := range plan.Repositories {
		item := PlanRepositoryView{
			Path:           repository.Path,
			TargetBranch:   repository.TargetBranch,
			DeliveryBranch: repository.DeliveryBranch,
			Dependencies:   []GateView{},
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
				item.Dependencies = append(item.Dependencies, GateView{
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

func repositoryView(policy delivery.Policy, repository delivery.RepositoryDelivery, name string) RepositoryView {
	view := RepositoryView{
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
		Dependencies:   make([]GateView, 0, len(repository.Gates)),
	}
	if repository.PullRequest.Number > 0 {
		view.CI, view.Approvals, view.Protection = repository.CI, repository.Approvals, repository.Protection
	}
	if repository.Status == delivery.Failed || repository.Status == delivery.Blocked {
		view.Blocker = repository.Recovery.Reason
		view.Recovery = &RecoveryView{
			RetryAllowed: repository.Recovery.RetryAllowed(),
			Reason:       repository.Recovery.Reason,
			NextAction:   repository.Recovery.NextAction,
			Revision:     strconv.Itoa(repository.Recovery.Revision),
		}
	}
	for _, gate := range repository.Gates {
		view.Dependencies = append(view.Dependencies, GateView{
			Label:        gateLabel(policy, gate.Kind, gate.Module, gate.Version),
			Status:       string(gate.Status),
			UpstreamPath: gate.UpstreamPath,
			Kind:         string(gate.Kind),
		})
	}
	return view
}

func eventView(event delivery.Event) EventView {
	return EventView{
		ID:         event.GroupUID + ":" + strconv.FormatInt(event.Seq, 10),
		Text:       event.Summary,
		At:         event.At,
		Repository: event.RepositoryPath,
		Kind:       event.Kind,
		Status:     event.Status,
	}
}

func groupView(group delivery.Group, events []delivery.Event) GroupView {
	names := make(map[string]string, len(group.Plan.Repositories))
	for _, repository := range group.Plan.Repositories {
		names[repository.Path] = repository.Name
	}
	view := GroupView{
		ID:               group.UID,
		IssueID:          group.IssueUID,
		Attempt:          group.Attempt,
		Status:           string(group.Status),
		Policy:           string(group.Policy),
		AcceptedAt:       group.AcceptedAt,
		CompletedAt:      group.CompletedAt,
		RemoteAuthorized: group.RemoteAuthorization == delivery.RemotePushAndDraftPR,
		Stages:           stagePaths(group.Plan),
		Repositories:     make([]RepositoryView, 0, len(group.Repositories)),
		Events:           make([]EventView, 0, len(events)),
	}
	for _, repository := range group.Repositories {
		view.Repositories = append(view.Repositories, repositoryView(group.Policy, repository, names[repository.Path]))
	}
	for _, event := range events {
		view.Events = append(view.Events, eventView(event))
	}
	return view
}
