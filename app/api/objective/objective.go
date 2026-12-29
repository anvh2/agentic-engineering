// Package objective is the contract of objectives: the initiatives of a
// project that own issues, documents, approvals, orchestration and one
// primary conversation (ADR-027).
package objective

import (
	"time"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

const (
	// MaxTextBytes bounds the description and the scope, each.
	MaxTextBytes = 32 * 1024
	// MaxReasonBytes bounds the reason of a change.
	MaxReasonBytes = 2000
)

// Stage is where an objective stands. It is derived on every read from its
// approvals, issues and acceptance, and never stored.
type Stage string

const (
	StageDraft          Stage = "DRAFT"
	StageApproved       Stage = "APPROVED"
	StageInProgress     Stage = "IN_PROGRESS"
	StageDeliveryReview Stage = "DELIVERY_REVIEW"
	StageAccepted       Stage = "ACCEPTED"
)

// By says who changes an objective: the Owner from the desktop, or an agent
// through the CLI, with the conversation its command came from.
type By struct {
	Name           string
	Actor          models.Actor
	ConversationID int64
	Reason         string
}

// Progress counts the planned issues. Reviewed ones passed independent review
// and are not done; Integrated ones are those of them that Antra found in the
// target branch.
type Progress struct {
	Total      int `json:"total"`
	Done       int `json:"done"`
	Reviewed   int `json:"reviewed"`
	Integrated int `json:"integrated"`
	Active     int `json:"active"`
}

// Issue is an issue of an objective with the facts its next step depends on.
type Issue struct {
	ID          int64              `json:"id"`
	Key         string             `json:"key"`
	Title       string             `json:"title"`
	Status      models.IssueStatus `json:"status"`
	ObjectiveID int64              `json:"objective_id,omitempty"`
	AssigneeID  *int64             `json:"assignee_id"`
	ReviewerID  *int64             `json:"reviewer_id"`
	// Planned says the issue was created under an approval; Antra starts only
	// planned issues.
	Planned   bool     `json:"planned"`
	DependsOn []string `json:"depends_on"`
	// Waiting are the dependencies that are neither done nor integrated.
	Waiting []string `json:"waiting"`
	// ExecutionID, Phase, Cause, Verdict and Review describe the current
	// execution; they are empty for an issue that never started.
	ExecutionID int64                 `json:"execution_id,omitempty"`
	Phase       models.ExecutionPhase `json:"phase,omitempty"`
	Cause       models.ExecutionCause `json:"cause,omitempty"`
	Verdict     models.ReviewVerdict  `json:"verdict,omitempty"`
	Review      string                `json:"review,omitempty"`
	// Reviewed says the current change passed independent review and waits for
	// acceptance. Integrated says Antra found that exact change in the target
	// branch, or the issue is done.
	Reviewed   bool `json:"reviewed"`
	Integrated bool `json:"integrated"`
	// Commits are the branch commits that hold the reviewed change.
	Commits []string `json:"commits,omitempty"`
}

// Released reports whether an issue that waits for this one may start. A done
// issue releases it. So does a reviewed change that is integrated, when the
// issue was planned under an objective's approval: a standalone issue keeps
// its own acceptance.
func (i Issue) Released() bool {
	return i.Status == models.IssueStatusDone || i.Planned && i.Reviewed && i.Integrated
}

// Document is a document of an objective.
type Document struct {
	ID       int64               `json:"id"`
	Key      string              `json:"key"`
	Type     models.DocumentType `json:"type"`
	Title    string              `json:"title"`
	Revision int64               `json:"revision"`
	// ApprovedRevision is the revision in the current approval, zero when the
	// document is outside it. ContentSHA256 is that of the latest revision.
	ApprovedRevision int64  `json:"approved_revision"`
	ContentSHA256    string `json:"content_sha256"`
	// Material says a revision after the approved one changes what was
	// approved.
	Material bool `json:"material"`
	// Verdict is that of the latest revision of a REPORT.
	Verdict models.ReportVerdict `json:"verdict,omitempty"`
	// Supersedes is the document this one replaces with its approval.
	Supersedes string    `json:"supersedes,omitempty"`
	Author     string    `json:"author"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Approvable reports whether a document type is part of what the Owner
// approves before the work. Reports and retrospectives describe it afterwards.
func Approvable(kind models.DocumentType) bool {
	return kind != models.DocumentTypeReport && kind != models.DocumentTypeRetrospective
}

// Summary is an objective in a list.
type Summary struct {
	models.Objective
	ProjectKey string   `json:"project_key"`
	Stage      Stage    `json:"stage"`
	Progress   Progress `json:"progress"`
	// ApprovalID is the current approval, zero for a draft. ChangePending says
	// a material change of it waits for the Owner.
	ApprovalID    int64      `json:"approval_id"`
	ApprovedAt    *time.Time `json:"approved_at"`
	AcceptedAt    *time.Time `json:"accepted_at"`
	ChangePending bool       `json:"change_pending"`
	// Ready says nothing blocks its acceptance: it waits only for the Owner.
	Ready bool `json:"ready"`
	// Plan is the key of the objective's plan, empty while it has none.
	Plan string `json:"plan"`
}

// Objective is one objective with everything that belongs to it.
type Objective struct {
	Summary
	// Conversation is the primary conversation; its ID is zero when there is
	// none. SharedWith names other objectives with the same one, which only
	// imported objectives can have.
	Conversation documentapi.Conversation `json:"conversation"`
	SharedWith   []string                 `json:"shared_with"`
	Documents    []Document               `json:"documents"`
	Issues       []Issue                  `json:"issues"`
	Events       []models.ObjectiveEvent  `json:"events"`
	// Approval and Acceptance are the events in force, nil without one.
	Approval   *models.ObjectiveEvent `json:"approval"`
	Acceptance *models.ObjectiveEvent `json:"acceptance"`
	// Blockers says why the objective cannot be accepted yet.
	Blockers []string `json:"blockers"`
}

// UnfinishedBlocker is the blocker of a planned issue that is neither done nor
// reviewed. Closing the issue removes it.
func UnfinishedBlocker(issueKey string) string {
	return issueKey + " is not finished and reviewed"
}

// PlanDocument is the objective's plan, if it has one.
func (o Objective) PlanDocument() (Document, bool) {
	for _, document := range o.Documents {
		if document.Type == models.DocumentTypePlan {
			return document, true
		}
	}
	return Document{}, false
}

// Report is the latest report of the objective, if it has one.
func (o Objective) Report() (Document, bool) {
	var latest Document
	for _, document := range o.Documents {
		if document.Type == models.DocumentTypeReport && document.ID > latest.ID {
			latest = document
		}
	}
	return latest, latest.ID != 0
}

// Create is a new objective.
type Create struct {
	ProjectID   int64
	Title       string
	Description string
	Scope       string
	By          By
}

// Update changes the objective's own text; a nil field stays. Version is the
// objective's version the author saw.
type Update struct {
	ObjectiveID int64
	Version     int64
	Title       *string
	Description *string
	Scope       *string
	By          By
}

// Approve is the Owner approving exactly what was shown: the objective at
// Version and each document at its revision.
type Approve struct {
	ObjectiveID int64              `json:"objective_id"`
	Version     int64              `json:"version"`
	Documents   []DocumentRevision `json:"documents"`
}

// DocumentRevision names one document revision.
type DocumentRevision struct {
	DocumentID int64 `json:"document_id"`
	Revision   int64 `json:"revision"`
}

// Accept is the Owner accepting exactly what was shown: the report revision
// and, for each planned issue, the execution and review it was judged on.
type Accept struct {
	ObjectiveID int64            `json:"objective_id"`
	Report      DocumentRevision `json:"report"`
	Issues      []ShownIssue     `json:"issues"`
	Note        string           `json:"note"`
}

// ShownIssue is a planned issue as the Owner saw it.
type ShownIssue struct {
	IssueID     int64  `json:"issue_id"`
	ExecutionID int64  `json:"execution_id"`
	Review      string `json:"review"`
}

// Attach puts a document under an objective, or makes it standalone when
// ObjectiveID is zero. Move allows taking it from another objective.
type Attach struct {
	DocumentID  int64
	ObjectiveID int64
	Move        bool
	By          By
}

// Group puts an issue under an objective, or makes it standalone when
// ObjectiveID is zero. It never authorizes the issue to start.
type Group struct {
	IssueID     int64
	ObjectiveID int64
	By          By
}

// PlanIssue makes an issue part of an objective's approved work, with the
// issues it waits for. It is what lets Antra start the issue.
type PlanIssue struct {
	ObjectiveID int64
	IssueID     int64
	DependsOn   []int64
	By          By
}

// Query selects the objectives of one project.
type Query struct {
	ProjectID int64
}

// SetConversation gives an objective its primary conversation. ConversationID
// names an existing one; zero starts a new one with AgentID, or with the Lead
// of the current one when AgentID is zero too.
type SetConversation struct {
	ObjectiveID    int64
	Version        int64
	ConversationID int64
	AgentID        int64
	By             By
}

// Lead is an active Lead agent a primary conversation can be with.
type Lead struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Harness string `json:"harness"`
}

// ConversationOptions is what the primary conversation can be: a new one with
// one of Leads, or one of Conversations.
type ConversationOptions struct {
	Leads         []Lead                     `json:"leads"`
	Conversations []documentapi.Conversation `json:"conversations"`
}

// Carrier is a prompt that carried objective notes to a Lead. ReplyError is
// the error of the reply that followed it in its conversation, if any.
type Carrier struct {
	FollowUp   models.MessageFollowUp
	At         time.Time
	ReplyError string
}

// FollowUp is where an objective's Lead follow-ups stand (ADR-024). Notes are
// those the Lead has not been given; Today counts the automatic turns of the
// last day against Cap; Due says a follow-up turn may start now.
type FollowUp struct {
	ObjectiveID    int64                    `json:"objective_id"`
	Objective      string                   `json:"objective"`
	Conversation   documentapi.Conversation `json:"conversation"`
	State          models.FollowUps         `json:"state"`
	Orchestration  models.Orchestration     `json:"orchestration"`
	ProjectID      int64                    `json:"project_id"`
	ConversationID int64                    `json:"conversation_id"`
	AgentID        int64                    `json:"agent_id"`
	Notes          []Note                   `json:"notes"`
	Today          int                      `json:"today"`
	Cap            int                      `json:"cap"`
	Due            bool                     `json:"due"`
}

// Note is one objective note.
type Note struct {
	Key   string    `json:"key"`
	Issue string    `json:"issue,omitempty"`
	Kind  string    `json:"kind"`
	Text  string    `json:"text"`
	At    time.Time `json:"at"`
}
