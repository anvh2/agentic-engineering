package work

import "github.com/anvh2/agentic-engineering/app/internal/models"

const (
	MaxCompletionReasonBytes = 2000
	MaxIssueTextBytes        = 128 * 1024
)

type Issue struct {
	models.Issue
	Comments   []models.IssueComment  `json:"comments"`
	Activities []models.IssueActivity `json:"activities"`
}
