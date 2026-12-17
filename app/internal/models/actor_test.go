package models

import (
	"context"
	"testing"
)

func TestActorDefaultsToTheHumanAndFollowsTheContext(t *testing.T) {
	ctx := context.Background()
	if got := ActorFrom(ctx); got != ActorHuman {
		t.Fatalf("default actor = %q", got)
	}
	if got := ActorFrom(WithActor(ctx, ActorRuntime)); got != ActorRuntime {
		t.Fatalf("runtime actor = %q", got)
	}
	if got := ActorFrom(WithActor(ctx, "")); got != ActorHuman {
		t.Fatalf("empty actor = %q", got)
	}
}
