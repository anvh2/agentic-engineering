package workflow

import (
	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
)

// DeliveryChoice is what the Director decided in the acceptance dialog.
type DeliveryChoice struct {
	Policy              delivery.Policy `json:"policy"`
	PlanRevision        string          `json:"planRevision"`
	RemoteAuthorized    bool            `json:"remoteAuthorized"`
	DependencyConfirmed bool            `json:"dependencyConfirmed"`
}
