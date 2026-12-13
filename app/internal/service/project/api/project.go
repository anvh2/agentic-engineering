package project

import (
	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
)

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
	DeliveryPolicy    delivery.Policy                     `json:"deliveryPolicy"`
}
