package store

import (
	"context"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

type actorKey struct{}

// WithActor attributes the writes made with ctx to actor. Requests that
// come from an agent (the Antra CLI) carry models.ActorRuntime so that the
// records they create are never attributed to the human Owner.
func WithActor(ctx context.Context, actor models.Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, actor)
}

// ActorFrom returns the actor attributed by WithActor. Writes without an
// explicit actor come from the desktop and default to models.ActorHuman.
func ActorFrom(ctx context.Context) models.Actor {
	if actor, ok := ctx.Value(actorKey{}).(models.Actor); ok && actor != "" {
		return actor
	}
	return models.ActorHuman
}
