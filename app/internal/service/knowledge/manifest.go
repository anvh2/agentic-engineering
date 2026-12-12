package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	knowledgeapi "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/api"
)

// LoadLocal validates a manifest and its referenced files without modifying the pack.
func LoadLocal(ctx context.Context, path string) (_ knowledgeapi.KnowledgePack, err error) {
	var p knowledgeapi.KnowledgePack
	if strings.TrimSpace(path) == "" {
		return p, errors.New("enter a local engineering-knowledge directory")
	}
	root, err := filepath.Abs(path)
	if err != nil {
		return p, err
	}
	manifest := "manifest.json"
	if strings.EqualFold(filepath.Ext(root), ".json") {
		manifest = filepath.Base(root)
		root = filepath.Dir(root)
	}
	if err := ctx.Err(); err != nil {
		return p, err
	}
	directory, err := os.OpenRoot(root)
	if err != nil {
		return p, err
	}
	defer func() { err = closeRoot(directory, err) }()
	raw, err := readFile(directory, manifest, maxManifestBytes)
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal(raw, &p); err != nil {
		return p, fmt.Errorf("%w: %w", knowledgeapi.ErrInvalidManifest, err)
	}
	if p.SchemaVersion != 1 || strings.TrimSpace(p.ID) == "" || len(p.Entries) == 0 || len(p.Entries) > 500 {
		return knowledgeapi.KnowledgePack{}, fmt.Errorf("%w: unsupported engineering-knowledge manifest", knowledgeapi.ErrInvalidManifest)
	}
	seen := make(map[string]bool, len(p.Entries))
	seenPaths := make(map[string]bool, len(p.Entries))
	for i := range p.Entries {
		if err := ctx.Err(); err != nil {
			return knowledgeapi.KnowledgePack{}, err
		}
		e := &p.Entries[i]
		if strings.TrimSpace(e.ID) == "" || seen[e.ID] {
			return knowledgeapi.KnowledgePack{}, fmt.Errorf("%w: duplicate or empty knowledge ID", knowledgeapi.ErrInvalidManifest)
		}
		seen[e.ID] = true
		if _, err := safeKnowledgeRelativePath(e.Path); err != nil || seenPaths[e.Path] {
			return knowledgeapi.KnowledgePack{}, fmt.Errorf("%w: knowledge entry %s has an invalid or duplicate path", knowledgeapi.ErrInvalidManifest, e.ID)
		}
		seenPaths[e.Path] = true
		if e.Kind == "" || (e.Load != "bootstrap" && e.Load != "on-demand") || strings.TrimSpace(e.Status) == "" {
			return knowledgeapi.KnowledgePack{}, fmt.Errorf("%w: knowledge entry %s is missing kind, load, or document status", knowledgeapi.ErrInvalidManifest, e.ID)
		}
		stat, err := directory.Stat(e.Path)
		if err != nil {
			return knowledgeapi.KnowledgePack{}, fmt.Errorf("inspect knowledge entry %s: %w", e.ID, err)
		}
		if !stat.Mode().IsRegular() || stat.Size() > maxDocumentBytes {
			return knowledgeapi.KnowledgePack{}, fmt.Errorf("invalid document size: %s", e.ID)
		}
		e.Bytes = stat.Size()
		e.Tokens = (stat.Size() + 3) / 4 // Coarse display estimate, not a model tokenizer.
	}
	p.Root = root
	p.Manifest = manifest
	p.Ref = "local"
	return p, nil
}

// ReadEntry resolves a document ID through the manifest, never through an unchecked path.
func ReadEntry(ctx context.Context, root, id string) (_ string, err error) {
	p, err := LoadLocal(ctx, root)
	if err != nil {
		return "", err
	}
	for _, e := range p.Entries {
		if e.ID != id {
			continue
		}
		directory, openErr := os.OpenRoot(p.Root)
		if openErr != nil {
			return "", openErr
		}
		defer func() { err = closeRoot(directory, err) }()
		if err := ctx.Err(); err != nil {
			return "", err
		}
		raw, err := readFile(directory, e.Path, maxDocumentBytes)
		if err != nil {
			return "", err
		}
		return string(raw), nil
	}
	return "", errors.New("document ID not found")
}
