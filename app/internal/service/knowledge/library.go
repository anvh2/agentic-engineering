package knowledge

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/go-logr/logr"

	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

type Library interface {
	Save(ctx context.Context, status models.KnowledgeStatus, documents map[string]string) ([]models.Knowledge, error)
	Delete(ctx context.Context, status models.KnowledgeStatus, name string) ([]models.Knowledge, error)
	SyncSource(ctx context.Context, source models.KnowledgeSource) (models.KnowledgeSource, teamapi.RoleSyncResult, error)
}

type Store interface {
	Knowledge(ctx context.Context, status models.KnowledgeStatus) ([]models.Knowledge, error)
	SaveKnowledge(ctx context.Context, status models.KnowledgeStatus, documents map[string]string) error
	DeleteKnowledge(ctx context.Context, status models.KnowledgeStatus, name string) error
	Settings(ctx context.Context) (models.Settings, error)
	SaveKnowledgeSourceAndRoles(ctx context.Context, source models.KnowledgeSource, from teamapi.RoleSource, definitions []teamapi.RoleDefinition) (teamapi.RoleSyncResult, error)
}

type library struct {
	store Store
	log   logr.Logger
}

func NewLibrary(store Store, log logr.Logger) Library {
	return &library{store: store, log: log}
}

func validStatus(status models.KnowledgeStatus) bool {
	return status == models.KnowledgeStatusPublished || status == models.KnowledgeStatusDraft
}

func (l *library) Save(ctx context.Context, status models.KnowledgeStatus, documents map[string]string) ([]models.Knowledge, error) {
	logger := l.log.WithName("Knowledge.Save")
	if !validStatus(status) {
		return nil, erp.IssueInvalid
	}
	for name := range documents {
		if strings.TrimSpace(name) == "" || name == "__proto__" || name == "constructor" || name == "prototype" {
			return nil, erp.IssueInvalid
		}
	}
	if len(documents) > 0 {
		if err := l.store.SaveKnowledge(ctx, status, documents); err != nil {
			logger.Error(err, "Store.SaveKnowledge")
			return nil, erp.Internal
		}
	}
	saved, err := l.store.Knowledge(ctx, status)
	if err != nil {
		logger.Error(err, "Store.Knowledge")
		return nil, erp.Internal
	}
	return saved, nil
}

func (l *library) Delete(ctx context.Context, status models.KnowledgeStatus, name string) ([]models.Knowledge, error) {
	logger := l.log.WithName("Knowledge.Delete")
	if !validStatus(status) || strings.TrimSpace(name) == "" {
		return nil, erp.IssueInvalid
	}
	if err := l.store.DeleteKnowledge(ctx, status, name); err != nil {
		logger.Error(err, "Store.DeleteKnowledge")
		return nil, erp.Internal
	}
	saved, err := l.store.Knowledge(ctx, status)
	if err != nil {
		logger.Error(err, "Store.Knowledge")
		return nil, erp.Internal
	}
	return saved, nil
}

func (l *library) SyncSource(ctx context.Context, source models.KnowledgeSource) (models.KnowledgeSource, teamapi.RoleSyncResult, error) {
	logger := l.log.WithName("Knowledge.SyncSource")
	var result teamapi.RoleSyncResult
	if source != (models.KnowledgeSource{}) {
		if !filepath.IsAbs(source.Root) {
			return models.KnowledgeSource{}, result, erp.IssueInvalid
		}
		from, definitions, err := LoadRoles(ctx, source.Root)
		if err != nil {
			logger.Error(err, "LoadRoles", "root", source.Root)
			return models.KnowledgeSource{}, result, erp.KnowledgeFailed
		}
		result, err = l.store.SaveKnowledgeSourceAndRoles(ctx, source, from, definitions)
		if err != nil {
			logger.Error(err, "Store.SaveKnowledgeSourceAndRoles")
			return models.KnowledgeSource{}, result, erp.Internal
		}
	}
	settings, err := l.store.Settings(ctx)
	if err != nil {
		logger.Error(err, "Store.Settings")
		return models.KnowledgeSource{}, result, erp.Internal
	}
	if settings.Metadata.KnowledgeSource == nil {
		return models.KnowledgeSource{}, result, nil
	}
	return *settings.Metadata.KnowledgeSource, result, nil
}
