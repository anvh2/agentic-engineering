package chat

import (
	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

type runResult struct {
	api.ChatResult
	scope   string
	harness models.Harness
	memory  *models.TurnContext
}
