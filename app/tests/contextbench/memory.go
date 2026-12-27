package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/go-logr/logr"

	api "github.com/anvh2/agentic-engineering/app/api/memory"
	"github.com/anvh2/agentic-engineering/app/internal/service/memory"
)

// memoryTranscript is what an agent gets from a search and the reads after it.
type memoryTranscript struct {
	Query string     `json:"query"`
	Found api.Found  `json:"found"`
	Texts []api.Text `json:"texts"`
}

// runMemoryQuery answers a labelled query from Project Memory the way an
// execution does: drafts left out, the first five sections read. The unit of
// a result is a section, so only a labelled section counts as relevant.
func runMemoryQuery(ctx context.Context, f fixture, query labelledQuery) (queryResult, time.Duration, time.Duration, error) {
	service := memory.New(f.db, logr.Discard())
	project := f.projectIDs[query.Project]
	start := time.Now()
	found, err := service.Search(ctx, api.Search{ProjectID: project, Text: query.Text})
	search := time.Since(start)
	if err != nil {
		return queryResult{}, 0, 0, err
	}
	result := queryResult{ID: query.ID}
	result.Queries = 1
	payload := memoryTranscript{Query: query.Text, Found: found, Texts: []api.Text{}}
	for i, hit := range slices.Concat(found.Approved, found.Outcomes, found.Drafts, found.Superseded) {
		if !strings.HasPrefix(hit.Ref, query.Project+"-") {
			result.ForeignProjectResults++
		}
		if hit.Status == api.StatusDraft {
			result.UnrequestedDraftResults++
		}
		result.SearchMatches.add(reads{Documents: 1, Bytes: hit.Bytes})
		if result.FirstRelevantRank == 0 && relevantHit(query.Relevant, hit) {
			result.FirstRelevantRank = i + 1
		}
		if i >= topResults {
			continue
		}
		text, err := service.Read(ctx, api.Read{ProjectID: project, Ref: hit.Ref})
		if err != nil {
			return queryResult{}, 0, 0, fmt.Errorf("read %s: %w", hit.Ref, err)
		}
		result.DocumentReads.add(reads{Documents: 1, Bytes: len(text.Content)})
		payload.Texts = append(payload.Texts, text)
	}
	if result.FirstRelevantRank > 0 && result.FirstRelevantRank <= topResults {
		result.RelevantInTopFive = 1
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return queryResult{}, 0, 0, err
	}
	result.PromptBytes = len(data)
	return result, search, time.Since(start), nil
}

func relevantHit(relevant []sectionRef, hit api.Hit) bool {
	source, _, _ := strings.Cut(hit.Ref, "#")
	return slices.ContainsFunc(relevant, func(ref sectionRef) bool {
		if hit.Heading != ref.Section && !strings.HasSuffix(hit.Heading, " > "+ref.Section) {
			return false
		}
		if ref.Revision == 0 {
			return strings.HasPrefix(source, ref.Key+"@x")
		}
		return source == fmt.Sprintf("%s@r%d", ref.Key, ref.Revision)
	})
}
