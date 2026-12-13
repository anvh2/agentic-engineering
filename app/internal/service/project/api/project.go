package project

import (
	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
)

// MaxRepositories bounds the repositories one project links.
const MaxRepositories = 16

type Repository struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

type Project struct {
	ID                string                              `json:"id"`
	Name              string                              `json:"name"`
	Description       string                              `json:"description"`
	IssuePrefix       string                              `json:"issuePrefix"`
	Profile           projectmodel.ProjectProfile         `json:"profile"`
	Sources           map[string][]string                 `json:"sources"`
	Tools             map[string]projectmodel.ProjectTool `json:"tools"`
	Environments      []projectmodel.ProjectEnvironment   `json:"environments"`
	Repositories      []Repository                        `json:"repositories"`
	DefaultRepository string                              `json:"defaultRepository"`
	Knowledge         map[string]string                   `json:"knowledge"`
	// DeliveryPolicy is the policy the acceptance dialog preselects. It never
	// authorizes a remote operation; the Director does that per acceptance.
	DeliveryPolicy delivery.Policy `json:"deliveryPolicy"`
}
