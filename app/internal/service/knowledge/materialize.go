package knowledge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
	for _, doc := range docs {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		rel, err := safeKnowledgeRelativePath(doc.entry.Path)
		if err != nil {
			return "", fmt.Errorf("document %s: %w", doc.entry.ID, err)
		}
		target := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return "", fmt.Errorf("create knowledge document directory: %w", err)
		}
		if err := os.WriteFile(target, doc.body, 0600); err != nil {
			return "", fmt.Errorf("write knowledge document %s: %w", doc.entry.ID, err)
		}
	}
	keep = true
	return dir, nil
}
