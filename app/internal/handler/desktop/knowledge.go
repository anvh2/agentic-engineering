package desktop

import (
	"github.com/anvh2/agentic-engineering/app/internal/models/apperr"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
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

func (s *KnowledgeSource) LoadLocal(path string) (knowledge.KnowledgePack, error) {
	ctx, err := s.session.get()
	if err != nil {
		return knowledge.KnowledgePack{}, err
	}
	pack, err := knowledge.LoadLocal(ctx, path)
	return pack, s.failure("load local knowledge pack", err)
}

func (s *KnowledgeSource) SyncGitHub(ref string) (knowledge.KnowledgePack, error) {
	ctx, err := s.session.get()
	if err != nil {
		return knowledge.KnowledgePack{}, err
	}
	pack, err := s.source.SyncGitHub(ctx, ref)
	return pack, s.failure("sync the official knowledge pack", err)
}

func (s *KnowledgeSource) SyncRepository(rawURL, selectedRef, manifest string) (knowledge.KnowledgePack, error) {
	ctx, err := s.session.get()
	if err != nil {
		return knowledge.KnowledgePack{}, err
	}
	pack, err := s.source.SyncRepository(ctx, rawURL, selectedRef, manifest)
	return pack, s.failure("sync the GitHub knowledge pack", err)
}

func (s *KnowledgeSource) ListGitRefs(rawURL string) ([]GitRef, error) {
	ctx, err := s.session.get()
	if err != nil {
		return nil, err
	}
	refs, err := s.source.ListGitRefs(ctx, rawURL)
	if err != nil {
		return nil, s.failure("list GitHub branches and tags", err)
	}
	result := make([]GitRef, 0, len(refs))
	for _, ref := range refs {
		result = append(result, GitRef{Name: ref.Name, Kind: ref.Kind})
	}
	return result, nil
}

func (s *KnowledgeSource) ImportJSON(raw string) (knowledge.KnowledgePack, error) {
	ctx, err := s.session.get()
	if err != nil {
		return knowledge.KnowledgePack{}, err
	}
	pack, err := s.source.ImportJSON(ctx, raw)
	return pack, s.failure("import the knowledge pack", err)
}

func (s *KnowledgeSource) ReadEntry(root, id string) (string, error) {
	ctx, err := s.session.get()
	if err != nil {
		return "", err
	}
	text, err := knowledge.ReadEntry(ctx, root, id)
	return text, s.failure("read the knowledge document", err)
}

func (s *KnowledgeSource) failure(operation string, err error) error {
	if err == nil {
		return nil
	}
	s.log.Error(err, "knowledge operation failed", "operation", operation)
	return apperr.KnowledgeFailed
}
