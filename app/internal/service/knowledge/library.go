package knowledge

import (
	"context"
	"path/filepath"
	"strings"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	model "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/model"
)

type Store interface {
	GlobalKnowledge(context.Context, model.Kind) (map[string]string, error)
	SaveGlobalKnowledge(context.Context, model.Kind, map[string]string) error
	DeleteGlobalKnowledge(context.Context, model.Kind, string) error
	KnowledgeSource(context.Context) (model.Source, error)
	SaveKnowledgeSourceAndRoles(context.Context, model.Source, teamapi.RoleSource, []teamapi.RoleDefinition) (teamapi.RoleSyncResult, error)
}

type Library struct {
	store Store
	log   logr.Logger
}

func NewLibrary(store Store, log logr.Logger) *Library {
	return &Library{store: store, log: log}
}

func validKind(kind model.Kind) bool { return kind == model.KindDocument || kind == model.KindDraft }

func (l *Library) GlobalKnowledge(ctx context.Context, kind model.Kind, records map[string]string) (map[string]string, error) {
	if !validKind(kind) {
		return nil, erp.IssueInvalid
	}
	for name := range records {
		if strings.TrimSpace(name) == "" || name == "__proto__" || name == "constructor" || name == "prototype" {
			return nil, erp.IssueInvalid
		}
	}
	if len(records) > 0 {
		if err := l.store.SaveGlobalKnowledge(ctx, kind, records); err != nil {
			l.log.Error(err, "save global knowledge")
			return nil, erp.IssueExecutionFailed
		}
	}
	return l.store.GlobalKnowledge(ctx, kind)
}

func (l *Library) DeleteGlobalKnowledge(ctx context.Context, kind model.Kind, name string) (map[string]string, error) {
	if !validKind(kind) || strings.TrimSpace(name) == "" {
		return nil, erp.IssueInvalid
	}
	if err := l.store.DeleteGlobalKnowledge(ctx, kind, name); err != nil {
		l.log.Error(err, "delete global knowledge")
		return nil, erp.IssueExecutionFailed
	}
	records, err := l.store.GlobalKnowledge(ctx, kind)
	if err != nil {
		l.log.Error(err, "read global knowledge")
		return nil, erp.IssueExecutionFailed
	}
	return records, nil
}

func (l *Library) KnowledgeSource(ctx context.Context, source model.Source) (model.Source, error) {
	saved, _, err := l.SyncKnowledgeSource(ctx, source)
	return saved, err
}

func (l *Library) SyncKnowledgeSource(ctx context.Context, source model.Source) (model.Source, teamapi.RoleSyncResult, error) {
	var result teamapi.RoleSyncResult
	if source != (model.Source{}) {
		if !filepath.IsAbs(source.Root) {
			return model.Source{}, result, erp.IssueInvalid
		}
		from, definitions, err := LoadRoles(ctx, source.Root)
		if err != nil {
			l.log.Error(err, "read knowledge roles", "root", source.Root)
			return model.Source{}, result, erp.KnowledgeFailed
		}
		result, err = l.store.SaveKnowledgeSourceAndRoles(ctx, source, from, definitions)
		if err != nil {
			l.log.Error(err, "save knowledge source and roles")
			return model.Source{}, result, erp.IssueExecutionFailed
		}
	}
	saved, err := l.store.KnowledgeSource(ctx)
	return saved, result, err
}
