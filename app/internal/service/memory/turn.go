package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	api "github.com/anvh2/agentic-engineering/app/api/memory"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

const (
	// maxCalls and maxItems bound the record of one turn.
	maxCalls = 100
	maxItems = 200
	// minAnswerBytes is the least room in which an answer is worth giving.
	minAnswerBytes = 1 << 10

	// The notes are identifiers, which the tracer's attributes require.
	noteRefused  = "refused_budget"
	noteRepeated = "repeated"
	noteFailed   = "failed"
	noteMissing  = "not_found"
)

type turns struct {
	memory Service
	budget int
}

// NewTurns bounds each turn to budget bytes; zero is the default.
func NewTurns(memory Service, budget int) api.Turns {
	if budget <= 0 {
		budget = api.DefaultTurnBytes
	}
	return &turns{memory: memory, budget: budget}
}

func (t *turns) Execution(projectID, issueID int64, manifest *models.ContextManifest) api.Access {
	turn := &turn{
		memory:    t.memory,
		projectID: projectID,
		reader:    api.Reader{IssueID: issueID},
		budget:    t.budget,
		limited:   true,
		reserve:   api.ReserveBytes,
		given:     map[string]bool{},
	}
	if manifest != nil {
		turn.entries = manifest.Entries
	}
	return turn
}

func (t *turns) Chat(projectID, conversationID int64) api.Access {
	return &turn{
		memory:    t.memory,
		projectID: projectID,
		reader:    api.Reader{ConversationID: conversationID},
		budget:    t.budget,
		given:     map[string]bool{},
	}
}

// turn is what one agent turn may take in from Project Memory and a record
// of what it did. The project and the reader are the turn's and never an
// argument.
type turn struct {
	memory    Service
	projectID int64
	reader    api.Reader
	entries   []models.ContextEntry
	budget    int
	limited   bool

	mu      sync.Mutex
	reserve int
	record  models.TurnContext
	items   int
	// given holds the answers with text, by reference and offset; a text
	// that was supplied to its end is there under its reference alone.
	given map[string]bool
}

func (t *turn) Record() *models.TurnContext {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.record.Calls) == 0 {
		return nil
	}
	record := t.record
	record.Calls = slices.Clone(record.Calls)
	record.Budget = t.budget
	return &record
}

// Search returns the JSON answer to a search.
func (t *turn) Search(ctx context.Context, search api.TurnSearch) ([]byte, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	call := models.ContextCall{Action: models.ContextActionSearch, At: time.Now().UTC()}
	if search.Limit > api.MaxTurnHits {
		return nil, erp.Invalidf("a search returns at most %d results", api.MaxTurnHits)
	}
	room := t.room(api.MaxFoundBytes)
	if room < minAnswerBytes {
		return t.notice(call, noteRefused, api.Notice{Note: spentNote})
	}
	found, err := t.memory.Search(ctx, api.Search{
		ProjectID:  t.projectID,
		Reader:     t.reader,
		Text:       search.Query,
		Type:       models.DocumentType(strings.ToUpper(strings.TrimSpace(search.Type))),
		Limit:      search.Limit,
		Drafts:     search.Drafts,
		Superseded: search.Superseded,
	})
	if err != nil {
		t.failed(call, err)
		return nil, err
	}
	answer := api.FoundAnswer{Found: found}
	body, err := t.fit(room, func(note string) ([]byte, error) {
		answer.Note = note
		return encode(answer)
	}, func(int) bool {
		answer.Cut++
		return dropHit(&answer.Found)
	})
	if err != nil {
		return nil, err
	}
	for _, hit := range slices.Concat(answer.Approved, answer.Outcomes, answer.Drafts, answer.Superseded) {
		call.Items = append(call.Items, models.ContextItem{Ref: hit.Ref, Status: string(hit.Status), Bytes: hit.Bytes})
	}
	t.keep(call, len(body))
	return body, nil
}

// Read returns the JSON answer to a read.
func (t *turn) Read(ctx context.Context, read api.TurnRead) ([]byte, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	call := models.ContextCall{Action: models.ContextActionRead, At: time.Now().UTC()}
	text, err := t.memory.Read(ctx, api.Read{
		ProjectID: t.projectID,
		Reader:    t.reader,
		Ref:       read.Ref,
		Offset:    read.Offset,
		Limit:     api.MaxTextBytes,
		Outline:   read.Outline,
	})
	if err != nil {
		t.failed(call, err)
		return nil, err
	}
	item := models.ContextItem{Ref: text.Ref, Status: string(text.Status), Bytes: text.Bytes, Offset: text.Offset}
	call.Items = []models.ContextItem{item}
	part := fmt.Sprintf("%s+%d", text.Ref, text.Offset)
	if t.given[part] && !read.Outline && !read.Again {
		return t.notice(call, noteRepeated, api.Notice{Ref: text.Ref, Note: "This turn was already supplied this text. Set again to true if your session no longer holds it."})
	}
	room := t.room(api.MaxTextBytes)
	reserved := room < minAnswerBytes && !read.Outline && t.requires(text.Ref)
	if reserved {
		room = min(t.reserve, api.MaxTextBytes)
	}
	if room < minAnswerBytes {
		return t.notice(call, noteRefused, api.Notice{Ref: text.Ref, Note: spentNote})
	}
	answer := api.TextAnswer{Text: text}
	changed := t.changed(text)
	body, err := t.fit(room, func(note string) ([]byte, error) {
		answer.Note = strings.TrimSpace(changed + " " + note)
		return encode(answer)
	}, func(over int) bool { return shorten(&answer.Text, over) })
	if err != nil {
		return nil, err
	}
	if !read.Outline {
		call.Items[0].Supplied = len(answer.Content)
		t.given[part] = true
		if answer.Next == 0 {
			t.given[text.Ref] = true
		}
	}
	if reserved {
		t.reserve -= len(body)
	}
	t.keep(call, len(body))
	return body, nil
}

const spentNote = "This turn's context budget is spent. Work with what you have, or say in your final response what is missing. Required entries of the issue's context list can still be read."

// room is how large the next answer may be.
func (t *turn) room(limit int) int {
	if !t.limited {
		return limit
	}
	return min(limit, t.budget-t.record.Bytes)
}

// requires reports whether a text is a required entry of the manifest that
// the turn does not hold in full.
func (t *turn) requires(ref string) bool {
	return !t.given[ref] && slices.ContainsFunc(t.entries, func(entry models.ContextEntry) bool {
		return entry.Required && entryRef(entry) == ref
	})
}

// changed says that the text is not the one the manifest listed.
func (t *turn) changed(text api.Text) string {
	for _, entry := range t.entries {
		if entry.Digest != "" && entryRef(entry) == text.Ref && entry.Digest != text.Digest {
			return "This is not the text that was listed under this reference; search for it."
		}
	}
	return ""
}

func entryRef(entry models.ContextEntry) string {
	if entry.Section > 0 {
		return sectionRef(entry.Ref, entry.Section)
	}
	return entry.Ref
}

// fit renders an answer and shortens it until it is no larger than room.
func (t *turn) fit(room int, render func(note string) ([]byte, error), shorten func(over int) bool) ([]byte, error) {
	for {
		body, err := render("")
		if err != nil {
			return nil, erp.Internal
		}
		if note := t.standing(len(body)); note != "" {
			body, err = render(note)
		}
		if err != nil {
			return nil, erp.Internal
		}
		if len(body) <= room {
			return body, nil
		}
		if !shorten(len(body) - room) {
			return nil, erp.Internal
		}
	}
}

// standing tells an agent that has used three quarters of its budget what is
// left of it.
func (t *turn) standing(size int) string {
	used := t.record.Bytes + size
	if used*4 < t.budget*3 {
		return ""
	}
	if used >= t.budget && !t.limited {
		return fmt.Sprintf("This turn took in %d KiB of project context, more than the %d KiB it should need.", used>>10, t.budget>>10)
	}
	return fmt.Sprintf("%d KiB of this turn's %d KiB of context are left.", max(t.budget-used, 0)>>10, t.budget>>10)
}

func (t *turn) notice(call models.ContextCall, why string, notice api.Notice) ([]byte, error) {
	body, err := encode(notice)
	if err != nil {
		return nil, erp.Internal
	}
	call.Note = why
	t.keep(call, len(body))
	return body, nil
}

func (t *turn) failed(call models.ContextCall, err error) {
	call.Note = noteFailed
	if errors.Is(err, erp.NotFound) {
		call.Note = noteMissing
	}
	t.keep(call, 0)
}

func (t *turn) keep(call models.ContextCall, size int) {
	call.Bytes, call.DurationUS = size, time.Since(call.At).Microseconds()
	t.record.Bytes += size
	if len(t.record.Calls) == maxCalls || t.items+len(call.Items) > maxItems {
		t.record.Omitted++
		return
	}
	t.items += len(call.Items)
	t.record.Calls = append(t.record.Calls, call)
}

// encode is JSON without the escapes that make Markdown longer.
func encode(value any) ([]byte, error) {
	var b bytes.Buffer
	encoder := json.NewEncoder(&b)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(b.Bytes()), nil
}

// dropHit takes out the last result of the group with the least authority.
func dropHit(found *api.Found) bool {
	for _, group := range []*[]api.Hit{&found.Superseded, &found.Drafts, &found.Outcomes, &found.Approved} {
		if n := len(*group); n > 0 {
			*group = (*group)[:n-1]
			return true
		}
	}
	return false
}

// shorten takes at least over bytes off a text; what is left out can be read
// from Next.
func shorten(text *api.Text, over int) bool {
	if n := len(text.Outline); n > 0 {
		text.Outline = text.Outline[:max(n-1-over/maxLabelBytes, 0)]
		return true
	}
	if text.Content == "" {
		return false
	}
	text.Content = text.Content[:boundary(text.Content, max(len(text.Content)-over, 0))]
	text.Next = text.Offset + len(text.Content)
	return true
}
