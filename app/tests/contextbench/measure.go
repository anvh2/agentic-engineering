package main

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime/metrics"
	"slices"
	"time"

	document "github.com/anvh2/agentic-engineering/app/api/document"
)

const (
	topResults  = 5
	timedPasses = 100
)

type reads struct {
	Documents int `json:"documents"`
	Bytes     int `json:"bytes"`
}

func (r *reads) add(other reads) {
	r.Documents += other.Documents
	r.Bytes += other.Bytes
}

type totals struct {
	Queries                 int   `json:"queries"`
	RelevantInTopFive       int   `json:"relevant_in_top_five"`
	UnrequestedDraftResults int   `json:"unrequested_draft_results"`
	ForeignProjectResults   int   `json:"foreign_project_results"`
	SearchCandidates        reads `json:"search_candidate_bodies"`
	SearchMatches           reads `json:"search_matched_bodies"`
	DocumentReads           reads `json:"document_reads"`
	GetLoadedRevisions      reads `json:"get_loaded_revision_bodies"`
	PromptBytes             int   `json:"prompt_bytes"`
}

type queryResult struct {
	ID                string `json:"id"`
	FirstRelevantRank int    `json:"first_relevant_rank"`
	totals
}

func (t *totals) add(other totals) {
	t.Queries += other.Queries
	t.RelevantInTopFive += other.RelevantInTopFive
	t.UnrequestedDraftResults += other.UnrequestedDraftResults
	t.ForeignProjectResults += other.ForeignProjectResults
	t.SearchCandidates.add(other.SearchCandidates)
	t.SearchMatches.add(other.SearchMatches)
	t.DocumentReads.add(other.DocumentReads)
	t.GetLoadedRevisions.add(other.GetLoadedRevisions)
	t.PromptBytes += other.PromptBytes
}

type latencies struct {
	MedianUS int64 `json:"median_us"`
	P95US    int64 `json:"p95_us"`
}

func percentiles(samples []time.Duration) latencies {
	slices.Sort(samples)
	middle := len(samples) / 2
	median := samples[middle]
	if len(samples)%2 == 0 {
		median = (samples[middle-1] + median) / 2
	}
	return latencies{MedianUS: median.Microseconds(), P95US: samples[(len(samples)*95+99)/100-1].Microseconds()}
}

type timings struct {
	Search   latencies `json:"search_latency"`
	Workflow latencies `json:"search_and_get_latency"`
}

type report struct {
	Commit          string            `json:"baseline_commit,omitempty"`
	GoVersion       string            `json:"go_version"`
	Platform        string            `json:"platform"`
	DocumentsSHA256 string            `json:"documents_sha256"`
	QueriesSHA256   string            `json:"queries_sha256"`
	Totals          totals            `json:"totals"`
	Scenarios       map[string]totals `json:"scenarios"`
	Queries         []queryResult     `json:"queries"`
	Performance     performance       `json:"performance"`
}

type performance struct {
	TimedPasses         int                `json:"timed_passes"`
	Overall             timings            `json:"overall"`
	Scenarios           map[string]timings `json:"scenarios"`
	CPUSecondsEstimate  float64            `json:"go_busy_cpu_seconds_estimate"`
	AllocatedBytes      uint64             `json:"go_heap_allocated_bytes"`
	MaxSampledHeapBytes uint64             `json:"max_sampled_go_heap_object_bytes"`
}

type durationSamples struct {
	search, workflow []time.Duration
}

func (s *durationSamples) add(search, workflow time.Duration) {
	s.search = append(s.search, search)
	s.workflow = append(s.workflow, workflow)
}

func (s durationSamples) timing() timings {
	return timings{Search: percentiles(s.search), Workflow: percentiles(s.workflow)}
}

// runner answers one labelled query: the pinned search or Project Memory.
type runner func(context.Context, fixture, labelledQuery) (queryResult, time.Duration, time.Duration, error)

func measure(ctx context.Context, f fixture, run runner) (report, error) {
	result := report{Scenarios: make(map[string]totals)}
	for _, query := range f.queries {
		measured, _, _, err := run(ctx, f, query)
		if err != nil {
			return report{}, fmt.Errorf("score %s: %w", query.ID, err)
		}
		result.Queries = append(result.Queries, measured)
		result.Totals.add(measured.totals)
		scenario := result.Scenarios[query.Scenario]
		scenario.add(measured.totals)
		result.Scenarios[query.Scenario] = scenario
	}
	perf, err := timeQueries(ctx, f, run)
	if err != nil {
		return report{}, err
	}
	result.Performance = perf
	return result, nil
}

func timeQueries(ctx context.Context, f fixture, run runner) (performance, error) {
	var all durationSamples
	scenarios := make(map[string]*durationSamples)
	for _, query := range f.queries {
		scenarios[query.Scenario] = &durationSamples{}
	}

	samples := []metrics.Sample{
		{Name: "/cpu/classes/total:cpu-seconds"},
		{Name: "/cpu/classes/idle:cpu-seconds"},
		{Name: "/memory/classes/heap/objects:bytes"},
		{Name: "/gc/heap/allocs:bytes"},
	}
	metrics.Read(samples)
	startCPU := samples[0].Value.Float64() - samples[1].Value.Float64()
	startAllocated := samples[3].Value.Uint64()
	maxHeap := samples[2].Value.Uint64()
	for range timedPasses {
		for _, query := range f.queries {
			_, search, workflow, err := run(ctx, f, query)
			if err != nil {
				return performance{}, fmt.Errorf("time %s: %w", query.ID, err)
			}
			all.add(search, workflow)
			scenarios[query.Scenario].add(search, workflow)
		}
		metrics.Read(samples)
		maxHeap = max(maxHeap, samples[2].Value.Uint64())
	}
	endCPU := samples[0].Value.Float64() - samples[1].Value.Float64()
	perf := performance{
		TimedPasses:         timedPasses,
		Overall:             all.timing(),
		Scenarios:           make(map[string]timings),
		CPUSecondsEstimate:  endCPU - startCPU,
		AllocatedBytes:      samples[3].Value.Uint64() - startAllocated,
		MaxSampledHeapBytes: maxHeap,
	}
	for scenario, samples := range scenarios {
		perf.Scenarios[scenario] = samples.timing()
	}
	return perf, nil
}

// transcript counts a fixed, JSON-encoded retrieval payload. Its raw bytes
// exist only in memory, including any synthetic values returned by old search.
type transcript struct {
	Query     string        `json:"query"`
	Matches   []promptMatch `json:"matches"`
	Documents []promptBody  `json:"documents"`
}

type promptMatch struct {
	Key      string `json:"key"`
	Title    string `json:"title"`
	Revision int64  `json:"revision"`
	Approved int64  `json:"approved_revision"`
	Snippet  string `json:"snippet"`
}

type promptBody struct {
	Key      string `json:"key"`
	Revision int64  `json:"revision"`
	Markdown string `json:"markdown"`
}

func runQuery(ctx context.Context, f fixture, query labelledQuery) (queryResult, time.Duration, time.Duration, error) {
	start := time.Now()
	found, err := f.db.Documents(ctx, document.Query{ProjectID: f.projectIDs[query.Project], Text: query.Text})
	search := time.Since(start)
	if err != nil {
		return queryResult{}, 0, 0, err
	}
	result := queryResult{ID: query.ID}
	result.Queries = 1
	result.SearchCandidates = f.projectSizes[query.Project]
	payload := transcript{Query: query.Text, Matches: []promptMatch{}, Documents: []promptBody{}}
	for i, match := range found {
		if match.ProjectKey != query.Project {
			result.ForeignProjectResults++
			continue
		}
		sizes := f.bodySizes[match.Key]
		if match.Revision < 1 || match.Revision > int64(len(sizes)) {
			return queryResult{}, 0, 0, fmt.Errorf("unexpected revision %d of %s", match.Revision, match.Key)
		}
		result.SearchMatches.add(reads{Documents: 1, Bytes: sizes[match.Revision-1]})
		if match.Revision > match.ApprovedRevision {
			result.UnrequestedDraftResults++
		}
		if result.FirstRelevantRank == 0 && relevantRevision(query.Relevant, match.Key, match.Revision) {
			result.FirstRelevantRank = i + 1
		}
		payload.Matches = append(payload.Matches, promptMatch{
			Key:      match.Key,
			Title:    match.Title,
			Revision: match.Revision,
			Approved: match.ApprovedRevision,
			Snippet:  match.Snippet,
		})
		if i >= topResults {
			continue
		}
		doc, err := f.db.Document(ctx, match.ID, 0)
		if err != nil {
			return queryResult{}, 0, 0, fmt.Errorf("read %s: %w", match.Key, err)
		}
		if doc.Shown.Number != match.Revision || len(doc.Shown.Content) != sizes[match.Revision-1] {
			return queryResult{}, 0, 0, fmt.Errorf("search and get disagree on %s revision %d", match.Key, match.Revision)
		}
		result.DocumentReads.add(reads{Documents: 1, Bytes: len(doc.Shown.Content)})
		for _, size := range sizes {
			result.GetLoadedRevisions.add(reads{Documents: 1, Bytes: size})
		}
		payload.Documents = append(payload.Documents, promptBody{Key: doc.Key, Revision: doc.Shown.Number, Markdown: doc.Shown.Content})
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

// The labels have already been validated against the seeded Markdown. The old
// result unit is the whole latest revision, so any label in that revision counts.
func relevantRevision(relevant []sectionRef, key string, revision int64) bool {
	return slices.ContainsFunc(relevant, func(ref sectionRef) bool {
		return ref.Key == key && ref.Revision == revision
	})
}
