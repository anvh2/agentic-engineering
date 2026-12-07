package memory

import (
	"context"

	"slices"
	"sort"
	"time"

	c "github.com/anvh2/agentic-engineering/app/internal/models/coordination"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

type objectiveRecord struct {
	objective c.Objective
	wakes     int
	status    string // empty while ACTIVE
}

func (r objectiveRecord) state() string {
	if r.status == "" {
		return "ACTIVE"
	}
	return r.status
}

type participantRecord struct {
	profile        c.ParticipantRecord
	created        time.Time
	read, notified int64
}

type Collaboration struct {
	*Knowledge
	objectives    map[string]objectiveRecord
	participants  map[string]participantRecord
	messages      []c.MessageInsert
	tasks         map[string]c.Task
	taskCreated   map[string]time.Time
	reviews       []c.Review
	coordProjects map[string]c.Project
}

func NewCollaboration() *Collaboration {
	return &Collaboration{
		Knowledge:     NewKnowledge(),
		objectives:    make(map[string]objectiveRecord),
		participants:  make(map[string]participantRecord),
		tasks:         make(map[string]c.Task),
		taskCreated:   make(map[string]time.Time),
		coordProjects: make(map[string]c.Project),
	}
}

var (
	_ store.Executions = (*Collaboration)(nil)
	_ store.Messages   = (*Collaboration)(nil)
	_ store.Tasks      = (*Collaboration)(nil)
	_ store.Reviews    = (*Collaboration)(nil)
)

func (s *Collaboration) InsertProject(ctx context.Context, p c.Project, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := s.coordProjects[p.ID]; ok {
		return store.ErrStale
	}
	if _, ok := s.projects[p.ID]; ok {
		return store.ErrStale
	}
	s.coordProjects[p.ID] = p
	return nil
}

func (s *Collaboration) hasProject(id string) bool {
	_, a := s.coordProjects[id]
	_, b := s.projects[id]
	return a || b
}

func (s *Collaboration) RequireProject(ctx context.Context, id string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.hasProject(id) {
		return store.ErrMissing
	}
	return nil
}

func (s *Collaboration) InsertObjective(ctx context.Context, o c.Objective, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.hasProject(o.ProjectID) {
		return store.ErrMissing
	}
	if _, ok := s.objectives[o.ID]; ok || o.WakeBudget < 0 {
		return store.ErrStale
	}
	s.objectives[o.ID] = objectiveRecord{objective: o}
	return nil
}

func (s *Collaboration) FindObjective(ctx context.Context, id string) (c.ObjectiveView, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return c.ObjectiveView{}, err
	}
	r, ok := s.objectives[id]
	if !ok {
		return c.ObjectiveView{}, store.ErrMissing
	}
	o := r.objective
	return c.ObjectiveView{ID: o.ID, Title: o.Title, Description: o.Description, AcceptanceCriteria: o.AcceptanceCriteria, Status: r.state()}, nil
}

func copyParticipant(p c.ParticipantRecord) c.ParticipantRecord {
	p.Languages = slices.Clone(p.Languages)
	p.Assigned = slices.Clone(p.Assigned)
	return p
}

func (s *Collaboration) InsertParticipant(ctx context.Context, p c.ParticipantRecord, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := s.objectives[p.ObjectiveID]; !ok {
		return store.ErrMissing
	}
	if _, ok := s.participants[p.ID]; ok {
		return store.ErrStale
	}
	for _, r := range s.participants {
		if r.profile.ObjectiveID == p.ObjectiveID && r.profile.Username == p.Username {
			return store.ErrStale
		}
	}
	s.participants[p.ID] = participantRecord{profile: copyParticipant(p), created: at}
	return nil
}

func (s *Collaboration) GetParticipantRecord(ctx context.Context, id string) (c.ParticipantRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return c.ParticipantRecord{}, err
	}
	p, ok := s.participants[id]
	if !ok {
		return c.ParticipantRecord{}, store.ErrMissing
	}
	return copyParticipant(p.profile), nil
}

func (s *Collaboration) ListParticipantRecords(ctx context.Context, id string) ([]c.ParticipantRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := []c.ParticipantRecord{}
	for _, p := range s.participants {
		if p.profile.ObjectiveID == id {
			out = append(out, copyParticipant(p.profile))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Username < out[j].Username })
	return out, nil
}

func (s *Collaboration) ListObjectiveParticipants(ctx context.Context, id string) ([]c.Participant, error) {
	records, err := s.ListParticipantRecords(ctx, id)
	if err != nil {
		return nil, err
	}
	var out []c.Participant
	for _, p := range records {
		out = append(out, c.Participant{Username: p.Username, Agent: p.Agent, AgentID: p.AgentID, Name: p.Name, Role: p.Role, Duty: p.Duty})
	}
	return out, nil
}

func (s *Collaboration) RequireRecipient(ctx context.Context, id, handle string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, p := range s.participants {
		if p.profile.ObjectiveID == id && p.profile.Username == handle {
			return nil
		}
	}
	return store.ErrMissing
}

// directorUsername is the sender of the Director's messages.
const directorUsername = "human"

func (s *Collaboration) FindMessageReplay(ctx context.Context, id, from, key string) (c.Message, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return c.Message{}, "", err
	}
	for _, m := range s.messages {
		if m.Message.ObjectiveID == id && m.Message.From == from && m.Key == key {
			return m.Message, m.Digest, nil
		}
	}
	return c.Message{}, "", store.ErrMissing
}

func (s *Collaboration) FindIssueMessageReplay(ctx context.Context, issueUID, key string) (c.Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return c.Message{}, err
	}
	for _, m := range s.messages {
		if m.Message.From == directorUsername && m.Key == key && s.origins[m.Message.Seq].issueUID == issueUID {
			return m.Message, nil
		}
	}
	return c.Message{}, store.ErrMissing
}

// originOf names the issue conversation and attempt a new message belongs to:
// the one it was bound to, or that of the run that wrote it.
func (s *Collaboration) originOf(in c.MessageInsert) messageOrigin {
	if in.Binding != nil {
		return messageOrigin{issueUID: in.Binding.IssueUID, attempt: in.Binding.Attempt}
	}
	if in.TurnID != nil {
		if run, ok := s.runs[*in.TurnID]; ok {
			return messageOrigin{issueUID: s.checkpoints[run.uid].checkpoint.IssueUID, attempt: run.attempt}
		}
	}
	return messageOrigin{}
}

func (s *Collaboration) InsertMessage(ctx context.Context, in c.MessageInsert) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	m := in.Message
	if _, ok := s.objectives[m.ObjectiveID]; !ok {
		return 0, store.ErrMissing
	}
	for _, r := range s.messages {
		if r.Message.ID == m.ID || (r.Message.ObjectiveID == m.ObjectiveID && r.Message.From == m.From && r.Key == in.Key) {
			return 0, store.ErrStale
		}
	}
	origin := s.originOf(in)
	if origin.issueUID != "" && m.From == directorUsername {
		for _, r := range s.messages {
			if r.Message.From == m.From && r.Key == in.Key && s.origins[r.Message.Seq].issueUID == origin.issueUID {
				return 0, store.ErrStale
			}
		}
	}
	in.Message.Seq = int64(len(s.messages)) + 1
	if origin.issueUID != "" {
		s.origins[in.Message.Seq] = origin
	}
	if in.TurnID != nil {
		id := *in.TurnID
		in.TurnID = &id
	}
	s.messages = append(s.messages, in)
	return in.Message.Seq, nil
}

func (s *Collaboration) ReadCursor(ctx context.Context, id string) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	p, ok := s.participants[id]
	if !ok {
		return 0, store.ErrMissing
	}
	return p.read, nil
}

func (s *Collaboration) AdvanceReadCursor(ctx context.Context, id string, seq int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if p, ok := s.participants[id]; ok {
		p.read = max(p.read, seq)
		s.participants[id] = p
	}
	return nil
}

func (s *Collaboration) ListInbox(ctx context.Context, p c.Principal, after int64, limit int) ([]c.Message, error) {
	return s.listMessages(ctx, p.ObjectiveID, after, limit, func(m c.Message) bool { return m.From != p.Username && (m.To == "" || m.To == p.Username) })
}

func (s *Collaboration) ListMessages(ctx context.Context, id string, after int64, limit int) ([]c.Message, error) {
	return s.listMessages(ctx, id, after, limit, func(c.Message) bool { return true })
}

func (s *Collaboration) listMessages(ctx context.Context, id string, after int64, limit int, visible func(c.Message) bool) ([]c.Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var out []c.Message
	for _, r := range s.messages {
		if limit >= 0 && len(out) >= limit {
			break
		}
		m := r.Message
		if m.ObjectiveID == id && m.Seq > after && visible(m) {
			out = append(out, m)
		}
	}
	return out, nil
}

func (s *Collaboration) ListTasks(ctx context.Context, id string) ([]c.Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := []c.Task{}
	for _, t := range s.tasks {
		if t.ObjectiveID == id {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := s.taskCreated[out[i].ID], s.taskCreated[out[j].ID]
		if a.Equal(b) {
			return out[i].ID < out[j].ID
		}
		return a.Before(b)
	})
	return out, nil
}

func (s *Collaboration) FindTask(ctx context.Context, id, taskID string) (c.Task, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return c.Task{}, err
	}
	t, ok := s.tasks[taskID]
	if !ok || t.ObjectiveID != id {
		return c.Task{}, store.ErrMissing
	}
	return t, nil
}

func (s *Collaboration) InsertTask(ctx context.Context, t c.Task) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := s.objectives[t.ObjectiveID]; !ok {
		return store.ErrMissing
	}
	if _, ok := s.tasks[t.ID]; ok {
		return store.ErrStale
	}
	t.Revision, t.Owner, t.Summary = 1, "", ""
	s.tasks[t.ID], s.taskCreated[t.ID] = t, t.UpdatedAt
	return nil
}

func (s *Collaboration) UpdateTask(ctx context.Context, t c.Task) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	old, ok := s.tasks[t.ID]
	if !ok || old.Revision != t.Revision {
		return store.ErrStale
	}
	old.Status, old.Owner, old.Summary, old.UpdatedAt = t.Status, t.Owner, t.Summary, t.UpdatedAt
	old.Revision++
	s.tasks[t.ID] = old
	return nil
}

func (s *Collaboration) CountSubmittedTasks(ctx context.Context, id string) (int, error) {
	tasks, err := s.ListTasks(ctx, id)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, t := range tasks {
		if t.Status == c.TaskSubmitted {
			n++
		}
	}
	return n, nil
}

func (s *Collaboration) FindAssignee(ctx context.Context, id string) (string, error) {
	ps, err := s.ListParticipantRecords(ctx, id)
	if err != nil {
		return "", err
	}
	for _, p := range ps {
		if p.Duty == c.DutyAssignee {
			return p.Username, nil
		}
	}
	return "", store.ErrMissing
}

func (s *Collaboration) CountReviewers(ctx context.Context, id string) (int, error) {
	ps, err := s.ListParticipantRecords(ctx, id)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, p := range ps {
		if p.Duty == c.DutyReviewer {
			n++
		}
	}
	return n, nil
}

func (s *Collaboration) FindReview(ctx context.Context, id string) (c.Review, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return c.Review{}, err
	}
	for _, r := range s.reviews {
		if r.ID == id {
			return r, nil
		}
	}
	return c.Review{}, store.ErrMissing
}

func (s *Collaboration) InsertReview(ctx context.Context, participantID string, r c.Review) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	p, ok := s.participants[participantID]
	if !ok || p.profile.ObjectiveID != r.ObjectiveID {
		return store.ErrMissing
	}
	for _, old := range s.reviews {
		if old.ID == r.ID {
			return store.ErrStale
		}
	}
	r.Reviewer = p.profile.Username
	s.reviews = append(s.reviews, r)
	return nil
}

func (s *Collaboration) ListReviews(ctx context.Context, id string) ([]c.Review, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := []c.Review{}
	for _, r := range s.reviews {
		if r.ObjectiveID == id {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *Collaboration) FindLatestVerdict(ctx context.Context, id string) (c.Verdict, error) {
	rs, err := s.ListReviews(ctx, id)
	if err != nil {
		return "", err
	}
	if len(rs) == 0 {
		return "", store.ErrMissing
	}
	return rs[len(rs)-1].Verdict, nil
}
