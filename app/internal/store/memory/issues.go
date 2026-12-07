// Package memory provides in-process persistence adapters for tests.
package memory

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// Issues is an isolated, concurrency-safe Working issue store.
// Project and agent relationships are seeded by the test fixture.
type Issues struct {
	mu           sync.RWMutex
	records      map[string]working.Issue
	order        []string
	projects     map[string]map[string]bool
	repositories map[string]bool
	agents       map[string]bool
	imported     bool
}

func NewIssues(projects []working.Project, agentIDs []string) *Issues {
	s := &Issues{
		records:      make(map[string]working.Issue),
		projects:     make(map[string]map[string]bool),
		repositories: make(map[string]bool),
		agents:       make(map[string]bool),
	}
	for _, project := range projects {
		links := make(map[string]bool)
		for _, repo := range project.Repositories {
			links[repo.ID] = true
			s.repositories[repo.ID] = true
		}
		s.projects[project.ID] = links
	}
	for _, id := range agentIDs {
		s.agents[id] = true
	}
	return s
}

func copyIssue(issue working.Issue) working.Issue {
	issue.Comments = append([]working.Comment{}, issue.Comments...)
	issue.Completions = slices.Clone(issue.Completions)
	return issue
}

func (s *Issues) WorkingIssues(ctx context.Context) ([]working.Issue, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result := make([]working.Issue, 0, len(s.order))
	for _, id := range s.order {
		result = append(result, copyIssue(s.records[id]))
	}
	return result, nil
}

func (s *Issues) WorkingIssue(ctx context.Context, id string) (working.Issue, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return working.Issue{}, err
	}
	issue, ok := s.records[id]
	if id == "" || !ok {
		return working.Issue{}, store.ErrMissing
	}
	return copyIssue(issue), nil
}

func (s *Issues) SaveWorkingIssue(ctx context.Context, issue working.Issue) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.write(issue, false)
}

func (s *Issues) ImportWorkingIssues(ctx context.Context, issues []working.Issue) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.imported {
		return nil
	}
	// Stage all changes so a failed import cannot leave partial records.
	original, order := s.records, s.order
	s.records = make(map[string]working.Issue, len(original)+len(issues))
	for id, issue := range original {
		s.records[id] = issue
	}
	s.order = slices.Clone(order)
	for _, issue := range issues {
		if err := s.write(issue, true); err != nil {
			s.records, s.order = original, order
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		s.records, s.order = original, order
		return err
	}
	s.imported = true
	return nil
}

// write requires the caller to hold the write lock.
func (s *Issues) write(issue working.Issue, importing bool) error {
	current, exists := s.records[issue.ID]
	if exists && importing {
		return nil
	}
	if current.Revision != issue.Revision {
		return store.ErrStale
	}
	links, projectExists := s.projects[issue.Project]
	if !importing && !projectExists {
		return store.ErrMissing
	}
	if !importing && issue.Repository != "" && !links[issue.Repository] {
		return store.ErrStale
	}
	if !issue.Status.Valid() || !issue.Priority.Valid() ||
		!issue.WorkspacePolicy.Allows(issue.CommitPolicy) {
		return fmt.Errorf("invalid issue fields")
	}
	if !projectExists {
		issue.Project = ""
	}
	if !s.repositories[issue.Repository] {
		issue.Repository = ""
	}
	if !s.agents[issue.Assignee] {
		issue.Assignee = ""
	}
	if !s.agents[issue.Reviewer] {
		issue.Reviewer = ""
	}
	if exists {
		if !current.Status.Allows(issue.Status) ||
			current.Status == working.InReview || current.Status == working.Done ||
			issue.Status == working.InReview || issue.Status == working.Done {
			return store.ErrStale
		}
		if current.IssueKey != "" {
			issue.IssueKey = current.IssueKey
		}
		issue.CreatedAt = current.CreatedAt
		issue.Comments = current.Comments
	} else {
		if !importing {
			issue.IssueKey = s.nextKey(issue.IssueKey)
			issue.Comments = nil
		}
		if issue.CreatedAt == "" {
			issue.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		}
		issue = copyIssue(issue)
		for i := range issue.Comments {
			issue.Comments[i].ID = ""
			if issue.Comments[i].At == "" {
				issue.Comments[i].At = issue.CreatedAt
			}
		}
		s.order = append(s.order, issue.ID)
	}
	issue.Revision++
	s.records[issue.ID] = copyIssue(issue)
	return nil
}

func (s *Issues) nextKey(key string) string {
	prefix := key + "-"
	var maxNumber int64
	for _, issue := range s.records {
		if suffix, ok := strings.CutPrefix(issue.IssueKey, prefix); ok {
			number, err := strconv.ParseInt(suffix, 10, 64)
			if err == nil && number > maxNumber {
				maxNumber = number
			}
		}
	}
	return fmt.Sprintf("%s%02d", prefix, maxNumber+1)
}

func (s *Issues) AppendIssueComment(ctx context.Context, id string, comment working.Comment) (working.Comment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return comment, err
	}
	issue, ok := s.records[id]
	if !ok {
		return comment, store.ErrMissing
	}
	for _, existing := range issue.Comments {
		if existing.ID == comment.ID && existing.ID != "" {
			comment.At = existing.At
			if existing.Body != strings.TrimSpace(comment.Body) {
				return comment, store.ErrStale
			}
			return comment, nil
		}
	}
	comment.At = time.Now().UTC().Format(time.RFC3339Nano)
	issue.Comments = append(issue.Comments, comment)
	s.records[id] = issue
	return comment, nil
}
