package models

import (
	"context"
)

type actorKey struct{}

// WithActor attributes the writes made with ctx to actor. Requests that
// come from an agent (the Antra CLI) carry ActorRuntime so that the
// records they create are never attributed to the human Owner.
func WithActor(ctx context.Context, actor Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, actor)
}

// ActorFrom returns the actor attributed by WithActor. Writes without an
// explicit actor come from the desktop and default to ActorHuman.
func ActorFrom(ctx context.Context) Actor {
	if actor, ok := ctx.Value(actorKey{}).(Actor); ok && actor != "" {
		return actor
	}
	return ActorHuman
}
