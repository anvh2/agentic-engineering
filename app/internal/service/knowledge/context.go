package knowledge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/external/github"
)

// BuildKnowledgeContext selects applicable knowledge without invoking an agent.
// The caller owns cleanup of the optional per-run document directory.
func BuildKnowledgeContext(ctx context.Context, request KnowledgeContextRequest) (KnowledgeContext, error) {
	var result KnowledgeContext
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
	entries, err := selectKnowledge(pack, request)
	if err != nil {
		return result, err
	}
	docs, err := readSelectedKnowledge(ctx, pack.Root, entries)
	if err != nil {
		return result, err
	}

	var (
		bootstrap      strings.Builder
		index          strings.Builder
		bootstrapBytes int
	)
	onDemand := make([]selectedKnowledge, 0, len(docs))
	for _, doc := range docs {
		entry := doc.entry
		event := KnowledgeTraceEvent{
			DocumentID:      entry.ID,
			Status:          entry.Status,
			SHA256:          doc.hash,
			EstimatedTokens: int64((len(doc.body) + 3) / 4),
		}
		if entry.Load == "bootstrap" {
			body := knowledgeMarkdownBody(doc.body)
			bootstrapBytes += len(body)
			if bootstrapBytes > knowledgeBootstrapLimit {
				return KnowledgeContext{}, errors.New("knowledge bootstrap body exceeds 24 KB limit")
			}
			fmt.Fprintf(&bootstrap, "\n--- %s (%s, %s) ---\n%s\n", entry.Title, entry.ID, entry.Status, body)
			result.Loaded = append(result.Loaded, entry.ID)
			event.Kind = "knowledge.selected"
		} else {
			onDemand = append(onDemand, doc)
			result.Available = append(result.Available, entry.ID)
			fmt.Fprintf(&index, "- %s | %s | %s | %s | %s\n", entry.ID, entry.Title, entry.Kind, entry.Description, entry.Path)
			event.Kind = "knowledge.available"
		}
		result.Events = append(result.Events, event)
	}
	result.Bootstrap = bootstrap.String()
	result.Index = index.String()
	result.EstimatedTokens = int64((len(result.Bootstrap) + len(result.Index) + 3) / 4)
	if len(onDemand) > 0 {
		result.Directory, err = materializeKnowledge(ctx, onDemand)
		if err != nil {
			return KnowledgeContext{}, err
		}
	}
	return result, nil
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

// RepositoryLanguages supplements configured languages with repository markers.
func RepositoryLanguages(root string, configured []string) []string {
	return repositoryLanguages(root, configured)
}
