package workflow

import (
	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
)

type DeliveryChoice struct {
	Policy           delivery.Policy `json:"policy"`
	PlanRevision     string          `json:"planRevision"`
	RemoteAuthorized bool            `json:"remoteAuthorized"`
}
