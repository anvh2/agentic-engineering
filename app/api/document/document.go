// Package document is the contract of project documents: Markdown that
// belongs to a project, kept in append-only revisions that the Owner
// approves one at a time (ADR-022).
package document

import (
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

const (
	// MaxContentBytes bounds one revision's Markdown.
	MaxContentBytes = 512 * 1024
	// MaxTitleBytes bounds a title.
	MaxTitleBytes = 200
	// MaxNoteBytes bounds a revision note.
	MaxNoteBytes = 2000
	// MaxCommandBytes bounds the command of a check evidence record.
	MaxCommandBytes = 2 * 1024
	// MaxCaptionBytes bounds a screenshot caption.
	MaxCaptionBytes = 500
	// MaxScenarioBytes bounds the scenario a screenshot shows.
	MaxScenarioBytes = 500
	// MaxNoteBodyBytes bounds a note evidence record.
	MaxNoteBodyBytes = 4 * 1024
	// MaxOutputBytes is how much of a command's output is kept: the tail.
	MaxOutputBytes = 16 * 1024
	// MaxImageBytes bounds a screenshot.
	MaxImageBytes = 2 * 1024 * 1024
	// SyncLocal is the sync status of every document until a remote exists.
	SyncLocal = "LOCAL"
	// OwnerAuthor is the author name of the Owner's revisions and approvals.
	OwnerAuthor = "Owner"
)

// Revision is one stored revision. Content is empty in lists.
type Revision struct {
	UID           string       `json:"uid"`
	Number        int64        `json:"number"`
	Base          int64        `json:"base"`
	Title         string       `json:"title"`
	Content       string       `json:"content,omitempty"`
	ContentSHA256 string       `json:"content_sha256"`
	Author        string       `json:"author"`
	Actor         models.Actor `json:"actor"`
	Note          string       `json:"note"`
	ApprovedAt    *time.Time   `json:"approved_at"`
	ApprovedBy    string       `json:"approved_by"`
	CreatedAt     time.Time    `json:"created_at"`
	// Subject is what a REPORT revision verifies; empty for other types.
	Subject models.ReportSubject  `json:"subject"`
	Impact  models.RevisionImpact `json:"impact"`
}

// Issue is an issue created from a plan, with the approved revision it came
// from and the issues it waits for.
type Issue struct {
	ID        int64              `json:"id"`
	Key       string             `json:"key"`
	Title     string             `json:"title"`
	Status    models.IssueStatus `json:"status"`
	Revision  int64              `json:"revision"`
	DependsOn []string           `json:"depends_on"`
}

// Conversation is a direct conversation in which a revision was shown.
type Conversation struct {
	ID        int64 `json:"id"`
	AgentID   int64 `json:"agent_id"`
	ProjectID int64 `json:"project_id"`
	// Title is the conversation's title, or its first message when it has
	// none; AgentName and AgentHarness name the agent it is with.
	Title        string    `json:"title"`
	AgentName    string    `json:"agent_name"`
	AgentHarness string    `json:"agent_harness"`
	Revision     int64     `json:"revision"`
	CreatedAt    time.Time `json:"created_at"`
	Archived     bool      `json:"archived,omitempty"`
}

// Summary is a document in a list or search result.
type Summary struct {
	models.Document
	ProjectKey string `json:"project_key"`
	// PlanKey is the key of the plan a REPORT verifies; empty otherwise.
	PlanKey string `json:"plan_key,omitempty"`
	// ObjectiveKey is the key of the objective the document belongs to.
	ObjectiveKey string `json:"objective_key,omitempty"`
	// Supersedes is the document this one replaces once it is approved, and
	// SupersededBy the approved document that replaced this one.
	Supersedes   string `json:"supersedes,omitempty"`
	SupersededBy string `json:"superseded_by,omitempty"`
	// Snippet is the text around the first match of a search.
	Snippet string `json:"snippet,omitempty"`
}

// Document is one document with the content of one revision, its history
// and what refers to it.
type Document struct {
	Summary
	// Shown is the revision Content belongs to: the latest unless another
	// was asked for.
	Shown         Revision       `json:"shown"`
	Revisions     []Revision     `json:"revisions"`
	Issues        []Issue        `json:"issues"`
	Conversations []Conversation `json:"conversations"`
	Sync          string         `json:"sync"`
}

// Template is the starting Markdown of a new document.
type Template struct {
	Type    models.DocumentType `json:"type"`
	Name    string              `json:"name"`
	Content string              `json:"content"`
	// Custom is true for a template read from the templates directory.
	Custom bool `json:"custom"`
}

// Author says who writes: the Owner from the desktop, or an agent through
// the CLI.
type Author struct {
	Name  string
	Actor models.Actor
}

// Create is a new document and its first revision.
type Create struct {
	ProjectID int64
	Type      models.DocumentType
	Title     string
	Content   string
	Note      string
	Author    Author
	// ConversationID is the direct conversation the document comes from.
	ConversationID int64
	// Report is set for a REPORT and only for a REPORT.
	Report *Report
	// ObjectiveID is the objective the document joins. A PLAN without one
	// starts its own objective.
	ObjectiveID int64
	// SupersedesID is the document this one replaces once the Owner approves
	// it; zero for none.
	SupersedesID int64
}

// Commit names a commit of a project repository. Repository is the
// repository name; it may be empty when the project has one repository.
type Commit struct {
	Repository string `json:"repository"`
	SHA        string `json:"sha"`
	// RepositoryID is filled by the service when it resolves Repository.
	RepositoryID int64 `json:"repository_id,omitempty"`
}

// Report is what a REPORT says besides its Markdown: the plan it verifies, a
// verdict and the commits it verified, at most one per repository.
type Report struct {
	PlanID  int64
	Verdict models.ReportVerdict
	Commits []Commit
}

// Update is a new revision. Base is the revision the author edited; when
// it is not the latest the update is refused as a conflict, so nobody
// overwrites a revision they have not seen.
type Update struct {
	DocumentID     int64
	Base           int64
	Title          string
	Content        string
	Note           string
	Author         Author
	ConversationID int64
	// Report is set for a REPORT and only for a REPORT.
	Report *Report
	// Impact says whether the revision changes what was approved; empty means
	// MATERIAL.
	Impact models.RevisionImpact
}

// Query selects documents of one project. Text matches the title and the
// latest content, every word; an empty Type means every type.
type Query struct {
	ProjectID int64
	Type      models.DocumentType
	Text      string
}

// Shown is a revision shown in a conversation: the plan card of the chat.
// The card refers to the stored revision; the chat keeps no copy of it.
type Shown struct {
	Summary
	Shown Revision  `json:"shown"`
	At    time.Time `json:"at"`
}
