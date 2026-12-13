package knowledge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/external/github"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/api"
)

// BuildKnowledgeContext selects applicable knowledge without invoking an agent.
// The caller owns cleanup of the optional per-run document directory.
func BuildKnowledgeContext(ctx context.Context, request knowledgeapi.KnowledgeContextRequest) (knowledgeapi.KnowledgeContext, error) {
	var result knowledgeapi.KnowledgeContext
	if strings.TrimSpace(request.Root) == "" {
		return result, errors.New("knowledge root required")
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	pack, err := LoadLocal(ctx, request.Root)
	if err != nil {
		return result, fmt.Errorf("load knowledge pack: %w", err)
	}
	result.PackID, result.Version, result.Status = pack.ID, pack.Version, pack.Status
	result.Revision, err = github.Revision(ctx, pack.Root)
	if err != nil {
		return result, err
	}
	if request.RepositoryDir != "" {
		request.Languages = repositoryLanguages(request.RepositoryDir, request.Languages)
	}
	for _, dir := range request.LanguageDirs {
		request.Languages = repositoryLanguages(dir, request.Languages)
	}
	entries, err := selectKnowledge(pack, request)
	if err != nil {
		return result, err
	}
	docs, err := readSelectedKnowledge(ctx, pack.Root, entries)
	if err != nil {
		return result, err
	}

	var (
		bootstrap strings.Builder
		index     strings.Builder
	)
	onDemand := make([]selectedKnowledge, 0, len(docs))
	inBootstrap, err := fitBootstrap(docs, request.ManifestFirst)
	if err != nil {
		return knowledgeapi.KnowledgeContext{}, err
	}
	for _, doc := range docs {
		entry := doc.entry
		event := knowledgeapi.KnowledgeTraceEvent{
			DocumentID:      entry.ID,
			Status:          entry.Status,
			SHA256:          doc.hash,
			EstimatedTokens: int64((len(doc.body) + 3) / 4),
		}
		if inBootstrap[entry.ID] {
			body := knowledgeMarkdownBody(doc.body)
			fmt.Fprintf(&bootstrap, "\n--- %s (%s, %s) ---\n%s\n", entry.Title, entry.ID, entry.Status, body)
			result.Loaded = append(result.Loaded, entry.ID)
			event.Kind = "knowledge.selected"
		} else {
			onDemand = append(onDemand, doc)
			result.Available = append(result.Available, entry.ID)
			event.Kind = "knowledge.available"
			if entry.Load == "bootstrap" {
				// A bootstrap document that was not injected stays reachable and is reported.
				event.Reason = reasonBootstrapBudget
				if request.ManifestFirst {
					event.Reason = reasonManifestFirst
				}
				result.Deferred = append(result.Deferred, entry.ID)
			}
		}
		result.Events = append(result.Events, event)
	}
	result.Bootstrap = bootstrap.String()
	if len(onDemand) > 0 || request.MaterializeDir != "" {
		if request.MaterializeDir == "" {
			result.Directory, err = materializeKnowledge(ctx, onDemand)
		} else {
			result.Directory = request.MaterializeDir
			err = materializeKnowledgeAt(ctx, result.Directory, onDemand)
		}
		if err != nil {
			return knowledgeapi.KnowledgeContext{}, err
		}
		// The index names the resolved file of each document so an agent opens it
		// directly instead of listing and searching the directory.
		for _, doc := range onDemand {
			entry := doc.entry
			rel, err := safeKnowledgeRelativePath(entry.Path)
			if err != nil && request.MaterializeDir == "" {
				return knowledgeapi.KnowledgeContext{}, errors.Join(fmt.Errorf("document %s: %w", entry.ID, err), os.RemoveAll(result.Directory))
			}
			if err != nil {
				return knowledgeapi.KnowledgeContext{}, fmt.Errorf("document %s: %w", entry.ID, err)
			}
			fmt.Fprintf(&index, "- %s | %s | %s | %s | %s | %s\n", entry.ID, entry.Title, entry.Kind, entry.Description, entry.Status, filepath.Join(result.Directory, rel))
		}
	}
	result.Index = index.String()
	result.EstimatedTokens = int64((len(result.Bootstrap) + len(result.Index) + 3) / 4)
	return result, nil
}

const (
	reasonBootstrapBudget = "bootstrap budget: read this document on demand"
	reasonManifestFirst   = "manifest-first: listed from the manifest, read this document on demand"
)

// bootstrapPriority orders bootstrap documents for the size budget: Engineering
// DNA first, then the role, then approved rules, then the remaining standards.
func bootstrapPriority(entry knowledgeapi.KnowledgeEntry) int {
	switch {
	case entry.Kind == "engineering":
		return 0
	case entry.Kind == KindRoles:
		return 1
	case strings.EqualFold(entry.Status, "approved"):
		return 2
	default:
		return 3
	}
}

// fitBootstrap chooses which bootstrap documents are injected within the
// 24 KB body budget. The limit is not raised: a document that does not fit is
// deferred to the on-demand index, in reverse priority order, and the caller
// reports it. Only Engineering DNA and the role must fit, or the context fails.
//
// Under manifestFirst only Engineering DNA, the role and approved documents are
// candidates at all: they are the content that binds every turn. Every other
// bootstrap document is listed from the manifest and read when relevant, so the
// manifest's own `load` field still decides what is eligible and nothing is
// hidden from discovery.
func fitBootstrap(docs []selectedKnowledge, manifestFirst bool) (map[string]bool, error) {
	candidates := make([]selectedKnowledge, 0, len(docs))
	for _, doc := range docs {
		if doc.entry.Load != "bootstrap" {
			continue
		}
		if manifestFirst && bootstrapPriority(doc.entry) > 2 {
			continue
		}
		candidates = append(candidates, doc)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return bootstrapPriority(candidates[i].entry) < bootstrapPriority(candidates[j].entry)
	})
	fit := make(map[string]bool, len(candidates))
	used := 0
	for _, doc := range candidates {
		size := len(knowledgeMarkdownBody(doc.body))
		if used+size > knowledgeBootstrapLimit {
			if bootstrapPriority(doc.entry) <= 1 {
				return nil, errors.New("knowledge bootstrap body exceeds 24 KB limit")
			}
			continue
		}
		used += size
		fit[doc.entry.ID] = true
	}
	return fit, nil
}

// repositoryLanguages supplements explicit agent languages with project markers.

func repositoryLanguages(root string, configured []string) []string {
	languages := append([]string(nil), configured...)
	for _, marker := range []struct{ path, language string }{
		{"go.mod", "go"}, {"tsconfig.json", "typescript"}, {"frontend/tsconfig.json", "typescript"}, {"app/go.mod", "go"}, {"app/frontend/tsconfig.json", "typescript"},
	} {
		if info, err := os.Stat(filepath.Join(root, marker.path)); err == nil && info.Mode().IsRegular() {
			found := false
			for _, language := range languages {
				if strings.EqualFold(language, marker.language) {
					found = true
					break
				}
			}
			if !found {
				languages = append(languages, marker.language)
			}
		}
	}
	return languages
}
