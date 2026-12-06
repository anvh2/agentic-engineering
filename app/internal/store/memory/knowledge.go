package memory

import (
	"context"
	"fmt"
	"maps"

	"github.com/anvh2/agentic-engineering/app/internal/models/team"
)

// Knowledge extends the shared in-memory store with desktop configuration.
type Knowledge struct {
	*Executions
	roles    map[string]string
	global   map[string]map[string]string
	imports  map[string]bool
	source   map[string]string
	settings *team.DesktopSettings
}

func NewKnowledge() *Knowledge {
	return &Knowledge{
		Executions: NewExecutions(),
		roles:      make(map[string]string),
		global:     make(map[string]map[string]string),
		imports:    make(map[string]bool),
	}
}

func copyRecords(records map[string]string) map[string]string {
	result := make(map[string]string, len(records))
	maps.Copy(result, records)
	return result
}

func (s *Knowledge) Roles(ctx context.Context) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return copyRecords(s.roles), nil
}

func (s *Knowledge) SaveRoles(ctx context.Context, records map[string]string, importing bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	s.roles = s.mergeRecords("WORKING_ROLES", s.roles, records, importing)
	return nil
}

func (s *Knowledge) GlobalKnowledge(ctx context.Context, kind string) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return copyRecords(s.global[kind]), nil
}

func (s *Knowledge) SaveGlobalKnowledge(ctx context.Context, kind string, records map[string]string, importing bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(records) > 0 && kind != "DOCUMENT" && kind != "DRAFT" {
		return fmt.Errorf("invalid knowledge kind %q", kind)
	}
	s.global[kind] = s.mergeRecords("GLOBAL_KNOWLEDGE_"+kind, s.global[kind], records, importing)
	return nil
}

func (s *Knowledge) DeleteGlobalKnowledge(ctx context.Context, kind, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	delete(s.global[kind], name)
	return nil
}

// mergeRecords requires the shared write lock. Imports preserve existing
// records and consume their marker even when the submitted batch is empty.
func (s *Knowledge) mergeRecords(key string, current, records map[string]string, importing bool) map[string]string {
	if importing && s.imports[key] {
		return current
	}
	next := copyRecords(current)
	for name, content := range records {
		if _, exists := next[name]; importing && exists {
			continue
		}
		next[name] = content
	}
	if importing {
		s.imports[key] = true
	}
	return next
}

func (s *Knowledge) KnowledgeSource(ctx context.Context) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return copyRecords(s.source), nil
}

func (s *Knowledge) SaveKnowledgeSource(ctx context.Context, source map[string]string, importing bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if importing && s.source != nil {
		return nil
	}
	s.source = map[string]string{
		"root":       source["root"],
		"repository": source["repository"],
		"ref":        source["ref"],
		"manifest":   source["manifest"],
	}
	return nil
}

func (s *Knowledge) DesktopSettings(ctx context.Context) (team.DesktopSettings, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return team.DesktopSettings{}, err
	}
	if s.settings == nil {
		return team.DefaultDesktopSettings(), nil
	}
	return *s.settings, nil
}

func (s *Knowledge) SaveDesktopSettings(ctx context.Context, settings team.DesktopSettings, importing bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if settings.Currency == "" {
		settings.Currency = "USD"
	}
	settings.BudgetEnforcement, settings.NativeProfile = settings.Enforcement(), settings.Profile()
	settings.KnowledgeLoading, settings.PersistentSessions = settings.Loading(), settings.Persistent()
	if settings.Currency != "USD" || settings.BudgetCents < 0 {
		return fmt.Errorf("invalid desktop settings")
	}
	if importing && s.settings != nil {
		return nil
	}
	s.settings = &settings
	return nil
}
