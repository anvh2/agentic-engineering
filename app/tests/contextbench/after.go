package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/go-logr/logr"
	"github.com/google/uuid"

	document "github.com/anvh2/agentic-engineering/app/api/document"
	api "github.com/anvh2/agentic-engineering/app/api/memory"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/memory"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

const (
	indexPasses  = 15
	updatePasses = 60
)

// afterReport adds what only Project Memory has to the measures it shares
// with the baseline.
type afterReport struct {
	MeasuredCommit string `json:"measured_commit"`
	report
	Memory memoryReport `json:"project_memory"`
}

type memoryReport struct {
	Sections  int   `json:"sections"`
	TextBytes int64 `json:"section_text_bytes"`
	// IndexBytes counts the database pages of the section table and of its
	// word index.
	IndexBytes int64 `json:"index_bytes"`
	// Rebuild is an open that rebuilds the index, Open one that does not.
	Rebuild latencies `json:"open_with_rebuild"`
	Open    latencies `json:"open_without_rebuild"`
	// Update stores a revision and its sections in one transaction.
	Update latencies `json:"revise_and_index"`
	// TurnBytes is what one turn is charged for a scenario's searches and the
	// first five sections of each.
	TurnBytes  map[string]int `json:"turn_bytes_per_scenario"`
	TurnBudget int            `json:"turn_budget_bytes"`
}

func measureMemory(ctx context.Context, f *fixture) (memoryReport, error) {
	result := memoryReport{TurnBytes: map[string]int{}, TurnBudget: api.DefaultTurnBytes}
	if err := measureTurns(ctx, *f, result.TurnBytes); err != nil {
		return result, fmt.Errorf("measure turns: %w", err)
	}
	if err := f.db.Close(); err != nil {
		return result, err
	}
	if err := measureIndex(ctx, f.path, &result); err != nil {
		return result, fmt.Errorf("measure the index: %w", err)
	}
	var opened, rebuilt []time.Duration
	for range indexPasses {
		took, err := timeOpen(ctx, f.path, false)
		if err != nil {
			return result, err
		}
		opened = append(opened, took)
		if took, err = timeOpen(ctx, f.path, true); err != nil {
			return result, err
		}
		rebuilt = append(rebuilt, took)
	}
	result.Open, result.Rebuild = percentiles(opened), percentiles(rebuilt)
	var err error
	if f.db, err = sqlite.OpenStore(ctx, f.path, sqlite.DefaultConfig()); err != nil {
		return result, err
	}
	result.Update, err = timeUpdates(ctx, *f)
	return result, err
}

// measureTurns answers the queries of a scenario in one turn, as one agent
// would, and reads what the turn was charged.
func measureTurns(ctx context.Context, f fixture, charged map[string]int) error {
	turns := memory.NewTurns(memory.New(f.db, logr.Discard()), 0)
	byScenario := map[string][]labelledQuery{}
	for _, query := range f.queries {
		key := query.Scenario + "/" + query.Project
		byScenario[key] = append(byScenario[key], query)
	}
	for key, queries := range byScenario {
		turn := turns.Execution(f.projectIDs[queries[0].Project], 0, nil)
		for _, query := range queries {
			body, err := turn.Search(ctx, api.TurnSearch{Query: query.Text})
			if err != nil {
				return err
			}
			var found api.FoundAnswer
			if err := json.Unmarshal(body, &found); err != nil {
				return err
			}
			hits := slices.Concat(found.Approved, found.Outcomes, found.Superseded)
			for _, hit := range hits[:min(len(hits), topResults)] {
				if _, err := turn.Read(ctx, api.TurnRead{Ref: hit.Ref}); err != nil {
					return fmt.Errorf("read %s: %w", hit.Ref, err)
				}
			}
		}
		if record := turn.Record(); record != nil {
			scenario, _, _ := strings.Cut(key, "/")
			charged[scenario] += record.Bytes
		}
	}
	return nil
}

func measureIndex(ctx context.Context, path string, result *memoryReport) (err error) {
	db, err := sqlite.Open(ctx, path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	if err := db.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(bytes), 0) FROM memory_sections`).Scan(&result.Sections, &result.TextBytes); err != nil {
		return err
	}
	return db.QueryRowContext(ctx, `SELECT coalesce(sum(pgsize), 0) FROM dbstat WHERE name LIKE '%memory%'`).Scan(&result.IndexBytes)
}

func timeOpen(ctx context.Context, path string, rebuild bool) (time.Duration, error) {
	if rebuild {
		db, err := sqlite.Open(ctx, path)
		if err != nil {
			return 0, err
		}
		_, err = db.ExecContext(ctx, `PRAGMA user_version = 0`)
		if err := errors.Join(err, db.Close()); err != nil {
			return 0, err
		}
	}
	start := time.Now()
	db, err := sqlite.OpenStore(ctx, path, sqlite.DefaultConfig())
	took := time.Since(start)
	if err != nil {
		return 0, err
	}
	return took, db.Close()
}

func timeUpdates(ctx context.Context, f fixture) (latencies, error) {
	id, err := f.db.DocumentID(ctx, "PORT-DOC-3")
	if err != nil {
		return latencies{}, err
	}
	current, err := f.db.Document(ctx, id, 0)
	if err != nil {
		return latencies{}, err
	}
	base := current.Shown.Number
	samples := make([]time.Duration, 0, updatePasses)
	for i := range updatePasses {
		update := document.Update{
			DocumentID: id,
			Base:       base,
			Title:      current.Title,
			Content:    fmt.Sprintf("%s\nPass %d.\n", current.Shown.Content, i),
			Note:       "benchmark",
			Author:     document.Author{Name: "fixture-writer", Actor: models.ActorRuntime},
		}
		start := time.Now()
		if base, err = f.db.ReviseDocument(ctx, update, uuid.NewString()); err != nil {
			return latencies{}, err
		}
		samples = append(samples, time.Since(start))
	}
	return percentiles(samples), nil
}
