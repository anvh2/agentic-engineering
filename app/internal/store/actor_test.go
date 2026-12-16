package store

import (
	"context"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestActorDefaultsToTheHumanAndFollowsTheContext(t *testing.T) {
	ctx := context.Background()
	if got := ActorFrom(ctx); got != models.ActorHuman {
		t.Fatalf("default actor = %q", got)
	}
	if got := ActorFrom(WithActor(ctx, models.ActorRuntime)); got != models.ActorRuntime {
		t.Fatalf("runtime actor = %q", got)
	}
	if got := ActorFrom(WithActor(ctx, "")); got != models.ActorHuman {
		t.Fatalf("empty actor = %q", got)
	}
}
