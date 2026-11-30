package memory

import (
	"context"
	"maps"
	"slices"

	"github.com/google/uuid"

	"github.com/anvh2/agentic-engineering/app/internal/models/team"
	registry "github.com/anvh2/agentic-engineering/app/internal/service/team"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// Agents combines the Working board and Team registry under one lock.
type Agents struct {
	*Board
	profiles map[string]team.Profile
	order []string
	imported bool
}

var _ registry.Repository = (*Agents)(nil)

func NewAgents() *Agents {
	return &Agents{
		Board: NewBoard(),
		profiles: make(map[string]team.Profile),
	}
}

func copyAgent(p team.Profile) team.Profile {
	p.Languages = append([]string{}, p.Languages...)
	p.Assigned = append([]string{}, p.Assigned...)
	p.AssignedGroups = append([]string{}, p.AssignedGroups...)
	return p
}

func validAgentID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id.String() == value && id.Variant() == uuid.RFC4122 &&
		(id.Version() == 4 || id.Version() == 7)
}

func (s *Agents) TeamAgents(ctx context.Context) ([]team.Profile, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result := make([]team.Profile, 0, len(s.order))
	for _, id := range s.order {
		result = append(result, copyAgent(s.profiles[id]))
	}
	return result, nil
}

// SaveTeamAgents stages the entire batch before publishing it. Omitted agents
// remain registered, matching the typed SQLite Team upsert contract.
func (s *Agents) SaveTeamAgents(ctx context.Context, profiles []team.Profile, importing bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if importing && s.imported {
		return nil
	}
	next := maps.Clone(s.profiles)
	order := slices.Clone(s.order)
	usernames := make(map[string]string, len(next))
	for id, p := range next {
		usernames[p.Username] = id
	}
	for _, p := range profiles {
		current, exists := next[p.ID]
		if importing && exists {
			continue
		}
		if !importing && !exists && !validAgentID(p.ID) {
			return store.ErrStale
		}
		if owner, ok := usernames[p.Username]; ok && owner != p.ID {
			return store.ErrStale
		}
		if exists {
			delete(usernames, current.Username)
		} else {
			order = append(order, p.ID)
		}
		usernames[p.Username] = p.ID
		next[p.ID] = copyAgent(p)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.profiles, s.order = next, order
	// Publish agent references atomically with the registry.
	s.Issues.agents = make(map[string]bool, len(next))
	for id := range next {
		s.Issues.agents[id] = true
	}
	if importing {
		s.imported = true
	}
	return nil
}
