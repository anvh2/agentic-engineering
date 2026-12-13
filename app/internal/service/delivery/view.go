package delivery

import (
	"strconv"

	deliveryapi "github.com/anvh2/agentic-engineering/app/internal/service/delivery/api"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
)

func planView(plan delivery.Plan, blockers []string) deliveryapi.PlanView {
	view := deliveryapi.PlanView{
		Revision:     plan.Revision,
		Policy:       string(plan.Policy),
		Repositories: make([]deliveryapi.PlanRepositoryView, 0, len(plan.Repositories)),
		Blockers:     append([]string{}, blockers...),
	}
	for _, repository := range plan.Repositories {
		view.Repositories = append(view.Repositories, deliveryapi.PlanRepositoryView{
			Path:           repository.Path,
			TargetBranch:   repository.TargetBranch,
			DeliveryBranch: repository.DeliveryBranch,
		})
	}
	return view
}

func repositoryView(repository deliveryapi.RepositoryDelivery, name string) deliveryapi.RepositoryView {
	view := deliveryapi.RepositoryView{
		Path:         repository.Path,
		Name:         name,
		Status:       string(repository.Status),
		TargetBranch: repository.TargetBranch,
		Branch:       repository.DeliveryBranch,
		Commit:       repository.DeliveryCommit,
		PatchPath:    repository.PatchPath,
		PRURL:        repository.PullRequest.URL,
		PRHead:       repository.PullRequest.Head,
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
	return view
}

func eventView(event deliveryapi.Event) deliveryapi.EventView {
	return deliveryapi.EventView{
		ID:         event.GroupUID + ":" + strconv.FormatInt(event.Seq, 10),
		Text:       event.Summary,
		At:         event.At,
		Repository: event.RepositoryPath,
		Kind:       event.Kind,
		Status:     event.Status,
	}
}

func groupView(group deliveryapi.Group, events []deliveryapi.Event) deliveryapi.GroupView {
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
		Repositories:     make([]deliveryapi.RepositoryView, 0, len(group.Repositories)),
		Events:           make([]deliveryapi.EventView, 0, len(events)),
	}
	for _, repository := range group.Repositories {
		view.Repositories = append(view.Repositories, repositoryView(repository, names[repository.Path]))
	}
	for _, event := range events {
		view.Events = append(view.Events, eventView(event))
	}
	return view
}
