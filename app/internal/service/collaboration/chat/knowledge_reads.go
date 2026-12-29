package chat

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"
)

const (
	// maxReadsBytes bounds the note file read after a turn.
	maxReadsBytes = 64 << 10
	// observedRead marks a document the agent read through the antra CLI, as
	// opposed to one that was selected, listed or injected.
	observedRead = "knowledge.read.observed"
)

// observedKnowledgeReads lists, in first-read order and without repeats, the
// documents the agent read from dir during the turn. The directory is rebuilt
// before every turn, so the list is that turn's. A missing or unreadable note
// is no evidence of a read, and says nothing about the agent not reading.
func observedKnowledgeReads(dir string) []string {
	file, err := os.Open(filepath.Join(dir, knowledgeapi.ReadsFile))
	if err != nil {
		return nil
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxReadsBytes))
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var ids []string
	for line := range strings.SplitSeq(string(raw), "\n") {
		id := strings.TrimSpace(line)
		if id == "" || len(id) > 256 || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}
