package desktop

import (
	"errors"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/api"
	"github.com/go-logr/logr"
)

type GitRef struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// KnowledgeSource is the Wails boundary for the knowledge service.
type KnowledgeSource struct {
	session *Session
	source  *knowledge.Source
	log     logr.Logger
}

func NewKnowledgeSource(session *Session, source *knowledge.Source, log logr.Logger) *KnowledgeSource {
	return &KnowledgeSource{session: session, source: source, log: log}
}

func (s *KnowledgeSource) SyncRepository(rawURL, selectedRef, manifest string) (knowledgeapi.KnowledgePack, error) {
	logger := s.log.WithName("KnowledgeSource.SyncRepository")
	ctx, err := s.session.get()
	if err != nil {
		return knowledgeapi.KnowledgePack{}, err
	}
	pack, err := s.source.SyncRepository(ctx, rawURL, selectedRef, manifest)
	if err != nil {
		logger.Error(err, "Source.SyncRepository")
		return pack, knowledgeError(err)
	}
	return pack, nil
}

func (s *KnowledgeSource) ListGitRefs(rawURL string) ([]GitRef, error) {
	logger := s.log.WithName("KnowledgeSource.ListGitRefs")
	ctx, err := s.session.get()
	if err != nil {
		return nil, err
	}
	refs, err := s.source.ListGitRefs(ctx, rawURL)
	if err != nil {
		logger.Error(err, "Source.ListGitRefs")
		return nil, knowledgeError(err)
	}
	result := make([]GitRef, 0, len(refs))
	for _, ref := range refs {
		result = append(result, GitRef{Name: ref.Name, Kind: ref.Kind})
	}
	return result, nil
}

func (s *KnowledgeSource) ImportJSON(raw string) (knowledgeapi.KnowledgePack, error) {
	logger := s.log.WithName("KnowledgeSource.ImportJSON")
	ctx, err := s.session.get()
	if err != nil {
		return knowledgeapi.KnowledgePack{}, err
	}
	pack, err := s.source.ImportJSON(ctx, raw)
	if err != nil {
		logger.Error(err, "Source.ImportJSON")
		return pack, knowledgeError(err)
	}
	return pack, nil
}

func (s *KnowledgeSource) LoadLocal(root string) (knowledgeapi.KnowledgePack, error) {
	logger := s.log.WithName("KnowledgeSource.LoadLocal")
	ctx, err := s.session.get()
	if err != nil {
		return knowledgeapi.KnowledgePack{}, err
	}
	pack, err := knowledge.LoadLocal(ctx, root)
	if err != nil {
		logger.Error(err, "knowledge.LoadLocal")
		return pack, knowledgeError(err)
	}
	return pack, nil
}

func (s *KnowledgeSource) ReadEntry(root, id string) (string, error) {
	logger := s.log.WithName("KnowledgeSource.ReadEntry")
	ctx, err := s.session.get()
	if err != nil {
		return "", err
	}
	text, err := knowledge.ReadEntry(ctx, root, id)
	if err != nil {
		logger.Error(err, "knowledge.ReadEntry")
		return text, knowledgeError(err)
	}
	return text, nil
}

// knowledgeError translates a knowledge failure into the catalog error that
// tells the Director what to correct. Other causes stay private.
func knowledgeError(err error) error {
	if errors.Is(err, knowledgeapi.ErrInvalidURL) {
		return erp.KnowledgeInvalidURL
	}
	if errors.Is(err, knowledgeapi.ErrInvalidRef) {
		return erp.KnowledgeInvalidRef
	}
	if errors.Is(err, knowledgeapi.ErrTooLarge) {
		return erp.KnowledgeTooLarge
	}
	if errors.Is(err, knowledgeapi.ErrInvalidJSON) {
		return erp.KnowledgeInvalidJSON
	}
	if errors.Is(err, knowledgeapi.ErrInvalidManifest) {
		return erp.KnowledgeInvalidManifest
	}
	return erp.KnowledgeFailed
}
