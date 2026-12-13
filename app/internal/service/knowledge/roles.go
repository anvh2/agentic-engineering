package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"strings"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	"github.com/anvh2/agentic-engineering/app/internal/external/github"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/api"
)

// KindRoles is the manifest kind of a role definition document.
const KindRoles = "roles"

// LoadRoles validates the pack at root and reads its role documents.
func LoadRoles(ctx context.Context, root string) (teamapi.RoleSource, []teamapi.RoleDefinition, error) {
	pack, err := LoadLocal(ctx, root)
	if err != nil {
		return teamapi.RoleSource{}, nil, err
	}
	return ExtractRoles(ctx, pack)
}

// ExtractRoles reads every role document of a pack. The list comes from the
// manifest `kind`, never from file names, so new roles need no code change.
// The role name is the title-cased directory of the document, which is how
// existing agents already reference an imported role.
func ExtractRoles(ctx context.Context, pack knowledgeapi.KnowledgePack) (teamapi.RoleSource, []teamapi.RoleDefinition, error) {
	source := teamapi.RoleSource{ID: pack.ID, Version: pack.Version}
	// A pack that is not a Git checkout has no revision; any other failure is real.
	revision, err := github.Revision(ctx, pack.Root)
	if err != nil {
		return source, nil, err
	}
	source.Revision = revision
	directory, err := os.OpenRoot(pack.Root)
	if err != nil {
		return source, nil, err
	}
	var definitions []teamapi.RoleDefinition
	names := map[string]string{}
	for _, entry := range pack.Entries {
		if entry.Kind != KindRoles {
			continue
		}
		if err := ctx.Err(); err != nil {
			return source, nil, closeRoot(directory, err)
		}
		raw, err := readFile(directory, entry.Path, maxDocumentBytes)
		if err != nil {
			return source, nil, closeRoot(directory, fmt.Errorf("read role %s: %w", entry.ID, err))
		}
		sum := sha256.Sum256(raw)
		checksum := hex.EncodeToString(sum[:])
		if entry.SHA256 != "" && !strings.EqualFold(entry.SHA256, checksum) {
			return source, nil, closeRoot(directory, fmt.Errorf("knowledge checksum mismatch: %s", entry.ID))
		}
		name := RoleName(entry)
		if name == "" || len(name) > 128 {
			return source, nil, closeRoot(directory, fmt.Errorf("role %s has no usable name", entry.ID))
		}
		if other, dup := names[name]; dup {
			return source, nil, closeRoot(directory, fmt.Errorf("roles %s and %s share the name %q", other, entry.ID, name))
		}
		names[name] = entry.ID
		definitions = append(definitions, teamapi.RoleDefinition{
			StableID:     entry.ID,
			Name:         name,
			Instructions: strings.TrimSpace(string(knowledgeMarkdownBody(raw))),
			Checksum:     checksum,
		})
	}
	return source, definitions, closeRoot(directory, nil)
}

// RoleName derives the role label from a role entry's directory.
func RoleName(entry knowledgeapi.KnowledgeEntry) string {
	dir := path.Base(path.Dir(entry.Path))
	if dir == "." || dir == "/" || dir == "" {
		dir = entry.ID
	}
	words := strings.Fields(strings.ReplaceAll(dir, "-", " "))
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}
