// Package document keeps project documents: Markdown in append-only
// revisions, approved by the Owner one revision at a time (ADR-022), and the
// evidence and reports that verify a plan. What a plan starts is its
// objective's (ADR-027).
package document

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/go-logr/logr"
	"github.com/google/uuid"

	api "github.com/anvh2/agentic-engineering/app/api/document"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

type Service interface {
	List(ctx context.Context, query api.Query) ([]api.Summary, error)
	// Resolve turns a numeric id, key or UID into a document id.
	Resolve(ctx context.Context, ref string) (int64, error)
	// Get reads a document with the content of revision, the latest when
	// revision is zero.
	Get(ctx context.Context, id, revision int64) (api.Document, error)
	Create(ctx context.Context, create api.Create) (api.Document, error)
	Update(ctx context.Context, update api.Update) (api.Document, error)
	// Approve records the Owner's approval of the latest revision of a document
	// that no objective approves. Only the desktop calls it.
	Approve(ctx context.Context, id, revision int64) (api.Document, error)
	Templates() []api.Template
	ConversationDocuments(ctx context.Context, conversationID int64) ([]api.Shown, error)
	// AddEvidence appends a verification record to a plan. The recorder and
	// its role come from the caller's authenticated agent.
	AddEvidence(ctx context.Context, add api.AddEvidence) (api.Evidence, error)
	// Evidence lists a plan's records without image bytes.
	Evidence(ctx context.Context, plan int64, filter api.EvidenceFilter) ([]api.Evidence, error)
	// EvidenceItem reads one record, such as EV-3, with its image bytes.
	EvidenceItem(ctx context.Context, plan int64, key string) (api.Evidence, error)
}

type Store interface {
	Documents(ctx context.Context, query api.Query) ([]api.Summary, error)
	DocumentID(ctx context.Context, ref string) (int64, error)
	Document(ctx context.Context, id, number int64) (api.Document, error)
	CreateDocument(ctx context.Context, create api.Create, uid, revisionUID, objectiveUID string) (int64, error)
	ReviseDocument(ctx context.Context, update api.Update, revisionUID string) (int64, error)
	ApproveDocumentRevision(ctx context.Context, id, number int64, by string) error
	ConversationDocuments(ctx context.Context, conversationID int64) ([]api.Shown, error)
	Project(ctx context.Context, id int64) (projectapi.Project, error)
	AddEvidence(ctx context.Context, record api.EvidenceRecord, uid string) (api.Evidence, error)
	Evidence(ctx context.Context, plan int64, filter api.EvidenceFilter) ([]api.Evidence, error)
	EvidenceItem(ctx context.Context, plan, number int64) (api.Evidence, error)
}

type Config struct {
	Store Store
	// TemplateDir holds Markdown templates that add to or replace the
	// built-in ones, one file per template.
	TemplateDir string
	// CommitExists reports whether a repository directory holds a commit; it
	// runs git with its command timeout. Without it no commit can be named.
	CommitExists func(ctx context.Context, dir, sha string) (bool, error)
	// Changed is told when a document changes, for the desktop to refresh.
	Changed func(documentID int64)
	Log     logr.Logger
}

type service struct {
	cfg Config
	log logr.Logger
}

func New(cfg Config) Service {
	return &service{cfg: cfg, log: cfg.Log.WithName("documents")}
}

func (s *service) List(ctx context.Context, query api.Query) ([]api.Summary, error) {
	logger := s.log.WithName("Service.List").WithValues("project_id", query.ProjectID)
	if query.Type != "" && !slices.Contains(models.DocumentTypes, query.Type) {
		return nil, erp.Invalidf("unknown document type %q", query.Type)
	}
	documents, err := s.cfg.Store.Documents(ctx, query)
	if err != nil {
		logger.Error(err, "Store.Documents")
		return nil, erp.Internal
	}
	return documents, nil
}

func (s *service) Resolve(ctx context.Context, ref string) (int64, error) {
	logger := s.log.WithName("Service.Resolve")
	id, err := s.cfg.Store.DocumentID(ctx, ref)
	if errors.Is(err, store.ErrMissing) {
		return 0, erp.NotFound
	}
	if err != nil {
		logger.Error(err, "Store.DocumentID")
		return 0, erp.Internal
	}
	return id, nil
}

func (s *service) Get(ctx context.Context, id, revision int64) (api.Document, error) {
	logger := s.log.WithName("Service.Get").WithValues("document_id", id)
	document, err := s.cfg.Store.Document(ctx, id, revision)
	if errors.Is(err, store.ErrMissing) {
		return api.Document{}, erp.NotFound
	}
	if err != nil {
		logger.Error(err, "Store.Document")
		return api.Document{}, erp.Internal
	}
	return document, nil
}

func (s *service) Create(ctx context.Context, create api.Create) (api.Document, error) {
	logger := s.log.WithName("Service.Create").WithValues("project_id", create.ProjectID)
	create.Title = strings.TrimSpace(create.Title)
	if create.Type == "" {
		create.Type = models.DocumentTypeGeneral
	}
	if !slices.Contains(models.DocumentTypes, create.Type) {
		return api.Document{}, erp.Invalidf("unknown document type %q", create.Type)
	}
	if create.ProjectID <= 0 {
		return api.Document{}, erp.Invalidf("a document belongs to a project")
	}
	if err := validText(create.Title, create.Content, create.Note); err != nil {
		return api.Document{}, err
	}
	if err := s.checkNewReport(ctx, &create); err != nil {
		return api.Document{}, err
	}
	if create.SupersedesID > 0 {
		replaced, err := s.Get(ctx, create.SupersedesID, 0)
		if errors.Is(err, erp.NotFound) || err == nil && replaced.ProjectID != create.ProjectID {
			return api.Document{}, erp.Invalidf("a document replaces a document of its own project")
		}
		if err != nil {
			return api.Document{}, err
		}
	}
	id, err := s.cfg.Store.CreateDocument(ctx, create, uuid.NewString(), uuid.NewString(), uuid.NewString())
	if errors.Is(err, store.ErrPlanExists) {
		return api.Document{}, erp.Conflictf("the objective already has a plan; store a new revision of it")
	}
	if errors.Is(err, store.ErrMissing) {
		return api.Document{}, erp.Invalidf("the document and its objective must be in the same project")
	}
	if err != nil {
		logger.Error(err, "Store.CreateDocument")
		return api.Document{}, erp.Internal
	}
	s.changed(id)
	return s.Get(ctx, id, 0)
}

func (s *service) Update(ctx context.Context, update api.Update) (api.Document, error) {
	logger := s.log.WithName("Service.Update").WithValues("document_id", update.DocumentID)
	if update.Impact != "" && update.Impact != models.ImpactMaterial && update.Impact != models.ImpactMinor {
		return api.Document{}, erp.Invalidf("the impact of a revision is MATERIAL or MINOR")
	}
	update.Title = strings.TrimSpace(update.Title)
	current, err := s.Get(ctx, update.DocumentID, 0)
	if err != nil {
		return api.Document{}, err
	}
	if update.Title == "" {
		update.Title = current.Title
	}
	if err := validText(update.Title, update.Content, update.Note); err != nil {
		return api.Document{}, err
	}
	if err := s.checkUpdatedReport(ctx, current, &update); err != nil {
		return api.Document{}, err
	}
	_, err = s.cfg.Store.ReviseDocument(ctx, update, uuid.NewString())
	if errors.Is(err, store.ErrStale) {
		return api.Document{}, erp.Conflictf("revision %d is not the latest; read the document again and apply your change to the latest revision", update.Base)
	}
	if err != nil {
		logger.Error(err, "Store.ReviseDocument")
		return api.Document{}, erp.Internal
	}
	s.changed(update.DocumentID)
	return s.Get(ctx, update.DocumentID, 0)
}

func validText(title, content, note string) error {
	switch {
	case title == "":
		return erp.Invalidf("a document needs a title")
	case len(title) > api.MaxTitleBytes:
		return erp.Invalidf("the title is longer than %d bytes", api.MaxTitleBytes)
	case len(content) > api.MaxContentBytes:
		return erp.Invalidf("the Markdown is longer than %d KiB", api.MaxContentBytes/1024)
	case len(note) > api.MaxNoteBytes:
		return erp.Invalidf("the note is longer than %d bytes", api.MaxNoteBytes)
	case !utf8.ValidString(title + content + note):
		return erp.Invalidf("a document is UTF-8 text")
	}
	return nil
}

func (s *service) Approve(ctx context.Context, id, revision int64) (api.Document, error) {
	logger := s.log.WithName("Service.Approve").WithValues("document_id", id)
	if models.ActorFrom(ctx) != models.ActorHuman {
		return api.Document{}, erp.Forbidden
	}
	err := s.cfg.Store.ApproveDocumentRevision(ctx, id, revision, api.OwnerAuthor)
	if errors.Is(err, store.ErrMissing) {
		return api.Document{}, erp.NotFound
	}
	if errors.Is(err, store.ErrObjectiveOwned) {
		return api.Document{}, erp.Conflictf("this document is approved with its objective")
	}
	if errors.Is(err, store.ErrStale) {
		return api.Document{}, erp.Conflictf("revision %d is no longer the latest; review the latest revision before approving", revision)
	}
	if err != nil {
		logger.Error(err, "Store.ApproveDocumentRevision")
		return api.Document{}, erp.Internal
	}
	s.changed(id)
	return s.Get(ctx, id, 0)
}

func (s *service) ConversationDocuments(ctx context.Context, conversationID int64) ([]api.Shown, error) {
	logger := s.log.WithName("Service.ConversationDocuments").WithValues("conversation_id", conversationID)
	shown, err := s.cfg.Store.ConversationDocuments(ctx, conversationID)
	if err != nil {
		logger.Error(err, "Store.ConversationDocuments")
		return nil, erp.Internal
	}
	return shown, nil
}

func (s *service) changed(id int64) {
	if s.cfg.Changed != nil {
		s.cfg.Changed(id)
	}
}
