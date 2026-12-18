package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"
)

func safeKnowledgeRelativePath(path string) (string, error) {
	if path == "" || filepath.IsAbs(path) || strings.Contains(path, "\\") {
		return "", errors.New("invalid knowledge path")
	}
	clean := filepath.Clean(path)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", errors.New("knowledge path escapes source")
	}
	if clean == ".git" || strings.HasPrefix(clean, ".git"+string(os.PathSeparator)) {
		return "", errors.New("git control path is not a knowledge document")
	}
	return clean, nil
}

func materializeKnowledge(ctx context.Context, docs []selectedKnowledge) (_ string, resultErr error) {
	dir, err := os.MkdirTemp("", "ae-knowledge-*")
	if err != nil {
		return "", fmt.Errorf("create knowledge directory: %w", err)
	}
	keep := false
	defer func() {
		if !keep {
			if err := os.RemoveAll(dir); err != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("remove incomplete knowledge directory: %w", err))
			}
		}
	}()
	if err := materializeKnowledgeAt(ctx, dir, docs); err != nil {
		return "", err
	}
	keep = true
	return dir, nil
}

func materializeKnowledgeAt(ctx context.Context, dir string, docs []selectedKnowledge) (resultErr error) {
	if !filepath.IsAbs(dir) {
		return errors.New("stable knowledge directory must be absolute")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create stable knowledge directory: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, root.Close()) }()
	for _, doc := range docs {
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := safeKnowledgeRelativePath(doc.entry.Path)
		if err != nil {
			return fmt.Errorf("document %s: %w", doc.entry.ID, err)
		}
		if err := root.MkdirAll(filepath.Dir(rel), 0700); err != nil {
			return fmt.Errorf("create knowledge document directory: %w", err)
		}
		if err := root.Remove(rel); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("replace knowledge document %s: %w", doc.entry.ID, err)
		}
		file, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return fmt.Errorf("create knowledge document %s: %w", doc.entry.ID, err)
		}
		_, writeErr := file.Write(doc.body)
		if err := errors.Join(writeErr, file.Close()); err != nil {
			return fmt.Errorf("write knowledge document %s: %w", doc.entry.ID, err)
		}
	}
	return nil
}

func writeKnowledgeIndex(dir string, selected knowledgeapi.KnowledgeContext, role string, docs []selectedKnowledge) error {
	index := knowledgeapi.KnowledgeIndex{Pack: selected.PackID, Version: selected.Version, Status: selected.Status, Revision: selected.Revision, Role: role, Documents: []knowledgeapi.IndexedDocument{}}
	for _, doc := range docs {
		rel, err := safeKnowledgeRelativePath(doc.entry.Path)
		if err != nil {
			return fmt.Errorf("document %s: %w", doc.entry.ID, err)
		}
		title := doc.entry.Title
		if title == "" {
			title = doc.entry.ID
		}
		index.Documents = append(index.Documents, knowledgeapi.IndexedDocument{
			ID: doc.entry.ID, Title: title, Kind: doc.entry.Kind, Status: doc.entry.Status,
			Description: doc.entry.Description, Required: doc.entry.Load == "bootstrap", Path: filepath.ToSlash(rel),
		})
	}
	raw, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		return fmt.Errorf("encode knowledge index: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, knowledgeapi.IndexFile), raw, 0o600); err != nil {
		return fmt.Errorf("write knowledge index: %w", err)
	}
	return nil
}
