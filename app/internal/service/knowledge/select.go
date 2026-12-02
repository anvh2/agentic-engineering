package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
)

type selectedKnowledge struct {
	entry KnowledgeEntry
	body  []byte
	hash  string
}

func knowledgeMarkdownBody(raw []byte) []byte {
	text := string(raw)
	if !strings.HasPrefix(text, "---\n") {
		return raw
	}
	closing := strings.Index(text[4:], "\n---\n")
	if closing == -1 {
		return raw
	}
	return []byte(text[4+closing+5:])
}

// A missing roles or languages filter applies to every role or language.
// The contract comes from engineering-knowledge/main, not inferred file paths.
func knowledgeApplicable(entry KnowledgeEntry, role string, languages []string) bool {
	if len(entry.Roles) > 0 {
		matched := false
		for _, allowed := range entry.Roles {
			if strings.EqualFold(strings.TrimSpace(allowed), strings.TrimSpace(role)) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if len(entry.Languages) == 0 {
		return true
	}
	for _, language := range languages {
		for _, allowed := range entry.Languages {
			if strings.EqualFold(strings.TrimSpace(language), strings.TrimSpace(allowed)) {
				return true
			}
		}
	}
	return false
}

func selectKnowledge(pack KnowledgePack, request KnowledgeContextRequest) ([]KnowledgeEntry, error) {
	assigned := make(map[string]bool, len(request.Assigned))
	for _, id := range request.Assigned {
		assigned[id] = true
	}
	groups := make(map[string]bool, len(request.AssignedGroups))
	for _, id := range request.AssignedGroups {
		groups[id] = true
	}
	knownGroups := make(map[string]bool, len(pack.Groups))
	for _, group := range pack.Groups {
		knownGroups[group.ID] = true
	}
	for id := range groups {
		if !knownGroups[id] {
			return nil, fmt.Errorf("knowledge group assignment %q is missing", id)
		}
	}
	selected := make([]KnowledgeEntry, 0, len(pack.Entries))
	for _, entry := range pack.Entries {
		if request.SkipRoleDocuments && entry.Kind == KindRoles {
			continue
		}
		if !knowledgeApplicable(entry, request.Role, request.Languages) {
			continue
		}
		if entry.Load == "bootstrap" || (entry.Load == "on-demand" && (assigned[entry.ID] || discoverForTask(entry, request) || (groups[entry.Group] && relevantGroupEntry(entry, request)))) {
			selected = append(selected, entry)
			delete(assigned, entry.ID)
		}
	}
	for id := range assigned {
		return nil, fmt.Errorf("knowledge assignment %q is missing or not applicable", id)
	}
	if len(selected) == 0 {
		return nil, errors.New("no applicable knowledge documents")
	}
	sort.SliceStable(selected, func(i, j int) bool {
		return selected[i].ID < selected[j].ID
	})
	return selected, nil
}

func readSelectedKnowledge(ctx context.Context, root string, entries []KnowledgeEntry) (_ []selectedKnowledge, err error) {
	directory, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer func() { err = closeRoot(directory, err) }()
	result := make([]selectedKnowledge, 0, len(entries))
	var total int
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		raw, err := readFile(directory, entry.Path, maxDocumentBytes)
		if err != nil {
			return nil, fmt.Errorf("read document %s: %w", entry.ID, err)
		}
		total += len(raw)
		if total > maxSelectedBytes {
			return nil, errors.New("selected knowledge exceeds the total size limit")
		}
		digest := sha256.Sum256(raw)
		hash := hex.EncodeToString(digest[:])
		if entry.SHA256 != "" && !strings.EqualFold(hash, entry.SHA256) {
			return nil, fmt.Errorf("knowledge checksum mismatch: %s", entry.ID)
		}
		result = append(result, selectedKnowledge{entry: entry, body: raw, hash: hash})
	}
	return result, nil
}

// discoverForTask uses manifest metadata, never paths or provider identities.
// Applicable language standards remain discoverable even without a group assignment.
func discoverForTask(entry KnowledgeEntry, request KnowledgeContextRequest) bool {
	if entry.Kind == "standards" && len(entry.Languages) > 0 {
		return true
	}
	for _, capability := range entry.Capabilities {
		if (request.Phase == "review" || request.Phase == "revise" || request.Phase == "complete verification") && capability == "quality" {
			return true
		}
		for _, word := range strings.FieldsFunc(strings.ToLower(request.Task), func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') }) {
			if word == strings.ToLower(capability) {
				return true
			}
		}
	}
	return false
}

func relevantGroupEntry(entry KnowledgeEntry, request KnowledgeContextRequest) bool {
	if request.Task == "" || entry.Kind == "standards" {
		return true
	}
	if discoverForTask(entry, request) {
		return true
	}
	for _, capability := range entry.Capabilities {
		if capability == "quality" {
			return true
		}
	}
	return false
}
