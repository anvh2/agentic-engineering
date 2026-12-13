package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	knowledgeapi "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/api"
)

// ImportJSON stores a self-contained manifest and its embedded document contents.
func (s *Source) ImportJSON(ctx context.Context, raw string) (_ knowledgeapi.KnowledgePack, err error) {
	if err := ctx.Err(); err != nil {
		return knowledgeapi.KnowledgePack{}, err
	}
	if len(raw) == 0 || len(raw) > 8<<20 {
		return knowledgeapi.KnowledgePack{}, fmt.Errorf("%w: JSON is empty or too large", knowledgeapi.ErrInvalidJSON)
	}
	var p knowledgeapi.KnowledgePack
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return p, fmt.Errorf("%w: %w", knowledgeapi.ErrInvalidJSON, err)
	}
	if p.SchemaVersion != 1 || strings.TrimSpace(p.ID) == "" || len(p.Entries) == 0 || len(p.Entries) > 500 {
		return knowledgeapi.KnowledgePack{}, fmt.Errorf("%w: it needs schema version 1, an ID and 1 to 500 entries", knowledgeapi.ErrInvalidManifest)
	}
	var payload struct {
		Entries []struct {
			ID      string  `json:"id"`
			Path    string  `json:"path"`
			Content *string `json:"content"`
		} `json:"entries"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return knowledgeapi.KnowledgePack{}, fmt.Errorf("%w: %w", knowledgeapi.ErrInvalidJSON, err)
	}
	if len(payload.Entries) != len(p.Entries) {
		return knowledgeapi.KnowledgePack{}, fmt.Errorf("%w: invalid entries", knowledgeapi.ErrInvalidManifest)
	}
	parent := filepath.Join(s.cacheDir, "inline-json")
	if err := os.MkdirAll(parent, 0700); err != nil {
		return knowledgeapi.KnowledgePack{}, err
	}
	root := filepath.Join(parent, fmt.Sprintf("%x", sha256.Sum256([]byte(raw))))
	if _, err := os.Stat(root); err == nil {
		p, err := LoadLocal(ctx, root)
		if err == nil {
			p.Ref = "inline-json"
		}
		return p, err
	} else if !os.IsNotExist(err) {
		return knowledgeapi.KnowledgePack{}, err
	}
	temp, err := os.MkdirTemp(parent, "import-*")
	if err != nil {
		return knowledgeapi.KnowledgePack{}, err
	}
	defer func() {
		if cleanupErr := os.RemoveAll(temp); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("remove incomplete knowledge import: %w", cleanupErr))
		}
	}()
	seenID, seenPath := map[string]bool{}, map[string]bool{}
	for i, e := range payload.Entries {
		if err := ctx.Err(); err != nil {
			return knowledgeapi.KnowledgePack{}, err
		}
		if e.ID == "" || e.ID != p.Entries[i].ID || e.Path != p.Entries[i].Path || seenID[e.ID] || seenPath[e.Path] {
			return knowledgeapi.KnowledgePack{}, fmt.Errorf("%w: duplicate or invalid document ID/path", knowledgeapi.ErrInvalidManifest)
		}
		seenID[e.ID] = true
		seenPath[e.Path] = true
		if e.Content == nil {
			return knowledgeapi.KnowledgePack{}, fmt.Errorf("%w: document %s has no content; use GitHub URL for path-only manifests", knowledgeapi.ErrInvalidManifest, e.ID)
		}
		if len(*e.Content) > 2<<20 {
			return knowledgeapi.KnowledgePack{}, fmt.Errorf("%w: document %s is too large", knowledgeapi.ErrInvalidManifest, e.ID)
		}
		if filepath.IsAbs(e.Path) || e.Path == "" || strings.Contains(e.Path, "\\") {
			return knowledgeapi.KnowledgePack{}, fmt.Errorf("%w: invalid document path", knowledgeapi.ErrInvalidManifest)
		}
		clean := filepath.Clean(e.Path)
		if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) || clean == "manifest.json" || clean == ".git" || strings.HasPrefix(clean, ".git"+string(os.PathSeparator)) {
			return knowledgeapi.KnowledgePack{}, fmt.Errorf("%w: unsafe document path", knowledgeapi.ErrInvalidManifest)
		}
		path := filepath.Join(temp, clean)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return knowledgeapi.KnowledgePack{}, err
		}
		if err := os.WriteFile(path, []byte(*e.Content), 0600); err != nil {
			return knowledgeapi.KnowledgePack{}, err
		}
	}
	p.Root = ""
	p.Repository = ""
	p.Ref = ""
	p.Manifest = ""
	manifest, err := json.Marshal(p)
	if err != nil {
		return knowledgeapi.KnowledgePack{}, err
	}
	if err := os.WriteFile(filepath.Join(temp, "manifest.json"), manifest, 0600); err != nil {
		return knowledgeapi.KnowledgePack{}, err
	}
	if _, err := LoadLocal(ctx, temp); err != nil {
		return knowledgeapi.KnowledgePack{}, err
	}
	// A concurrent import of the same immutable payload may win the rename.
	renameErr := os.Rename(temp, root)
	var statErr error
	if renameErr != nil {
		_, statErr = os.Stat(root)
	}
	if statErr != nil {
		return knowledgeapi.KnowledgePack{}, errors.Join(renameErr, statErr)
	}
	p, err = LoadLocal(ctx, root)
	if err != nil {
		return p, err
	}
	p.Ref = "inline-json"
	return p, nil
}
