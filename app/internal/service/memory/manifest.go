package memory

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	api "github.com/anvh2/agentic-engineering/app/api/memory"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// commitDigits is how much of a commit hash an entry keeps: enough to be
// unique, at a quarter of the tokens.
const commitDigits = 12

// Resolve checks that every entry of a manifest names a text of the project
// and returns the manifest as it is stored: exact references, digests and
// statuses. One entry that does not resolve refuses the whole manifest.
func (s *service) Resolve(ctx context.Context, projectID int64, manifest models.ContextManifest) (models.ContextManifest, error) {
	if manifest.Version != models.ContextManifestVersion {
		return models.ContextManifest{}, erp.Invalidf("a context manifest has version %d", models.ContextManifestVersion)
	}
	if len(manifest.Entries) > models.MaxContextEntries {
		return models.ContextManifest{}, erp.Invalidf("a context manifest has at most %d entries", models.MaxContextEntries)
	}
	out := models.ContextManifest{Version: manifest.Version, Entries: make([]models.ContextEntry, 0, len(manifest.Entries))}
	for _, entry := range manifest.Entries {
		resolved, err := s.resolve(ctx, projectID, entry)
		if err != nil {
			return models.ContextManifest{}, err
		}
		same := func(other models.ContextEntry) bool {
			return other.Ref == resolved.Ref && other.Section == resolved.Section
		}
		if slices.ContainsFunc(out.Entries, same) {
			return models.ContextManifest{}, erp.Invalidf("context entry %s is listed twice", entry.Ref)
		}
		out.Entries = append(out.Entries, resolved)
	}
	return out, nil
}

// Refresh returns a stored manifest with what its entries are now. An entry
// that no longer resolves stays, as missing: work can start without it.
func (s *service) Refresh(ctx context.Context, projectID int64, manifest models.ContextManifest) models.ContextManifest {
	manifest.Entries = slices.Clone(manifest.Entries)
	for i, entry := range manifest.Entries {
		resolved, err := s.resolve(ctx, projectID, entry)
		if errors.Is(err, erp.Conflict) || errors.Is(err, erp.InvalidArgument) {
			manifest.Entries[i].Status = string(api.StatusMissing)
		}
		if err == nil {
			manifest.Entries[i].Status = resolved.Status
		}
	}
	return manifest
}

func (s *service) resolve(ctx context.Context, projectID int64, entry models.ContextEntry) (models.ContextEntry, error) {
	entry.Ref, entry.Reason = strings.TrimSpace(entry.Ref), strings.TrimSpace(entry.Reason)
	if entry.Reason == "" || len(entry.Reason) > models.MaxContextReasonBytes || !utf8.ValidString(entry.Reason) || strings.ContainsAny(entry.Reason, "\r\n") {
		return entry, erp.Invalidf("context entry %s needs a reason: one line of at most %d bytes", entry.Ref, models.MaxContextReasonBytes)
	}
	if entry.Kind == models.ContextKindCode {
		return s.resolveCode(ctx, projectID, entry)
	}
	if entry.Kind != models.ContextKindDocument && entry.Kind != models.ContextKindOutcome {
		return entry, erp.Invalidf("the kind of a context entry is %s, %s or %s", models.ContextKindDocument, models.ContextKindOutcome, models.ContextKindCode)
	}
	// Only the digest and the standing are wanted, not the text.
	text, err := s.Read(ctx, api.Read{ProjectID: projectID, Ref: entry.Ref, Section: entry.Section, Limit: 1})
	if errors.Is(err, erp.NotFound) {
		return entry, erp.Invalidf("context entry %s was not found in this project", entry.Ref)
	}
	if err != nil {
		return entry, err
	}
	if (entry.Kind == models.ContextKindOutcome) != (text.Status == api.StatusOutcome) {
		return entry, erp.Invalidf("context entry %s is not a %s", entry.Ref, entry.Kind)
	}
	if entry.Digest != "" && entry.Digest != text.Digest {
		return entry, erp.Conflictf("the text of context entry %s is not the one its digest names", entry.Ref)
	}
	ref, section, _ := parseRef(text.Ref)
	entry.Ref, entry.Section = sourceRef(ref.Key, ref.Revision, ref.ExecutionID), section
	entry.Digest, entry.Status = text.Digest, string(text.Status)
	return entry, nil
}

func (s *service) resolveCode(ctx context.Context, projectID int64, entry models.ContextEntry) (models.ContextEntry, error) {
	logger := s.log.WithName("Service.resolveCode").WithValues("project_id", projectID)
	at, path, hasPath := strings.Cut(entry.Ref, ":")
	split := strings.LastIndex(at, "@")
	if !hasPath || split <= 0 || entry.Section != 0 || entry.Digest != "" {
		return entry, erp.Invalidf("a code entry is repository@commit:path, without section or digest")
	}
	commit := at[split+1:]
	project, err := s.store.Project(ctx, projectID)
	if errors.Is(err, store.ErrMissing) {
		return entry, erp.NotFound
	}
	if err != nil {
		logger.Error(err, "Store.Project")
		return entry, erp.Internal
	}
	repository, found := linkedRepository(project, at[:split])
	if !found {
		return entry, erp.Invalidf("context entry %s: no such repository is linked to the project", entry.Ref)
	}
	hash, err := workspace.FileAt(ctx, repository.LocalPath, commit, path)
	if err != nil {
		logger.Error(err, "workspace.FileAt", "repository", repository.Name)
		return entry, erp.Internal
	}
	if hash == "" {
		return entry, erp.Invalidf("context entry %s: the repository holds no such file at that commit", entry.Ref)
	}
	entry.Ref, entry.Status = repository.Name+"@"+hash[:commitDigits]+":"+path, ""
	return entry, nil
}

func linkedRepository(project projectapi.Project, name string) (models.Repository, bool) {
	at := slices.IndexFunc(project.Repositories, func(r models.Repository) bool { return strings.EqualFold(r.Name, name) })
	if at < 0 {
		return models.Repository{}, false
	}
	return project.Repositories[at], true
}
