package project

import "github.com/anvh2/agentic-engineering/app/internal/models"

const MaxRepositories = 16

type Project struct {
	models.Project
	Repositories []models.Repository `json:"repositories"`
}
