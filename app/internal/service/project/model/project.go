package project

import delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"

// MaxRepositories bounds the repositories one project links.
const MaxRepositories = 16

type Repository struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

type ProjectProfile struct {
	Application  string `json:"application"`
	Architecture string `json:"architecture"`
	Languages    string `json:"languages"`
	Frameworks   string `json:"frameworks"`
	Storage      string `json:"storage"`
	Capabilities string `json:"capabilities"`
	Exclude      string `json:"exclude"`
	Instructions string `json:"instructions"`
}

type ProjectTool struct {
	Enabled bool   `json:"enabled"`
	Notes   string `json:"notes"`
}

type ProjectEnvironment struct {
	Name   string `json:"name"`
	Access string `json:"access"`
	Target string `json:"target"`
	Tools  string `json:"tools"`
}

type Project struct {
	ID                string                 `json:"id"`
	Name              string                 `json:"name"`
	Description       string                 `json:"description"`
	IssuePrefix       string                 `json:"issuePrefix"`
	Profile           ProjectProfile         `json:"profile"`
	Sources           map[string][]string    `json:"sources"`
	Tools             map[string]ProjectTool `json:"tools"`
	Environments      []ProjectEnvironment   `json:"environments"`
	Repositories      []Repository           `json:"repositories"`
	DefaultRepository string                 `json:"defaultRepository"`
	Knowledge         map[string]string      `json:"knowledge"`
	// DeliveryPolicy is the policy the acceptance dialog preselects. It never
	// authorizes a remote operation; the Director does that per acceptance.
	DeliveryPolicy delivery.Policy `json:"deliveryPolicy"`
	// DeliveryDependencies declares which linked repositories build on others.
	DeliveryDependencies []delivery.Dependency `json:"deliveryDependencies"`
}
