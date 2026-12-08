package memory

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"sort"
	"time"

	c "github.com/anvh2/agentic-engineering/app/internal/models/coordination"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

type sessionRecord struct {
	session c.TurnSession
	state   string
}
type turnRecord struct {
	start  c.TurnStart
	finish c.TurnFinish
	state  string
}
type tokenRecord struct {
	turn    string
	expires time.Time
	revoked bool
}

type Turns struct {
	*Collaboration
	sessions  map[string]sessionRecord
	turns     map[string]turnRecord
	turnOrder []string
	tokens    map[string]tokenRecord
	usage     []c.UsageRecord
	snapshots map[string]c.ParticipantRecord
}

var _ store.Coordination = (*Turns)(nil)

func NewTurns() *Turns {
	return &Turns{Collaboration: NewCollaboration(), sessions: make(map[string]sessionRecord), turns: make(map[string]turnRecord), tokens: make(map[string]tokenRecord), snapshots: make(map[string]c.ParticipantRecord)}
}

func (s *Turns) FindTurnParticipant(ctx context.Context, id string) (c.TurnParticipant, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return c.TurnParticipant{}, err
	}
	p, ok := s.participants[id]
	if !ok {
		return c.TurnParticipant{}, store.ErrMissing
	}
	o := s.objectives[p.profile.ObjectiveID]
	return c.TurnParticipant{ObjectiveID: p.profile.ObjectiveID, Username: p.profile.Username, Provider: p.profile.Agent, Workdir: p.profile.Workdir, Status: o.state(), WakeBudget: o.objective.WakeBudget, WakesUsed: o.wakes}, nil
}
func (s *Turns) SettleObjective(ctx context.Context, id, status string, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	o, ok := s.objectives[id]
	if !ok {
		return store.ErrMissing
	}
	if o.state() != "ACTIVE" {
		return nil
	}
	owned := func(sessionID string) bool {
		return s.participants[s.sessions[sessionID].session.ParticipantID].profile.ObjectiveID == id
	}
	for _, t := range s.turns {
		if t.state == "RUNNING" && owned(t.start.SessionID) {
			return store.ErrStale
		}
	}
	for key, r := range s.sessions {
		if r.state == "ACTIVE" && owned(key) {
			r.state = "CLOSED"
			s.sessions[key] = r
		}
	}
	o.status = status
	s.objectives[id] = o
	return nil
}
func (s *Turns) CountWake(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	o, ok := s.objectives[id]
	if !ok || o.wakes >= o.objective.WakeBudget {
		return store.ErrStale
	}
	o.wakes++
	s.objectives[id] = o
	return nil
}
func (s *Turns) FindActiveSession(ctx context.Context, id string) (c.TurnSession, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return c.TurnSession{}, err
	}
	for _, r := range s.sessions {
		if r.session.ParticipantID == id && r.state == "ACTIVE" {
			session := r.session
			session.LaunchFingerprint = s.latestLaunchFingerprint(session.ID)
			return session, nil
		}
	}
	return c.TurnSession{}, store.ErrMissing
}

// latestLaunchFingerprint reads the launch fingerprint of the session's latest
// linked run, as the SQLite store does.
func (s *Turns) latestLaunchFingerprint(sessionID string) string {
	for _, turnID := range slices.Backward(s.turnOrder) {
		if s.turns[turnID].start.SessionID != sessionID {
			continue
		}
		run, ok := s.runs[turnID]
		if !ok {
			continue
		}
		var launch c.RunBinding
		if json.Unmarshal(run.launch, &launch) != nil {
			return ""
		}
		return launch.LaunchFingerprint
	}
	return ""
}
func (s *Turns) InsertSession(ctx context.Context, in c.TurnSession) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := s.participants[in.ParticipantID]; !ok {
		return store.ErrMissing
	}
	if _, ok := s.sessions[in.ID]; ok {
		return store.ErrStale
	}
	for _, r := range s.sessions {
		if r.session.ParticipantID == in.ParticipantID && r.state == "ACTIVE" {
			return store.ErrStale
		}
	}
	s.sessions[in.ID] = sessionRecord{in, "ACTIVE"}
	return nil
}
func (s *Turns) RetireIdleSession(ctx context.Context, id string, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	r := s.sessions[id]
	if r.state != "ACTIVE" {
		return store.ErrStale
	}
	for _, t := range s.turns {
		if t.start.SessionID == id && t.state == "RUNNING" {
			return store.ErrStale
		}
	}
	r.state = "CLOSED"
	s.sessions[id] = r
	return nil
}
func (s *Turns) InsertTurn(ctx context.Context, in c.TurnStart) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := s.sessions[in.SessionID]; !ok {
		return store.ErrMissing
	}
	if _, ok := s.turns[in.ID]; ok {
		return store.ErrTurnRunning
	}
	for _, t := range s.turns {
		if t.start.SessionID == in.SessionID && t.state == "RUNNING" {
			return store.ErrTurnRunning
		}
	}
	s.turns[in.ID] = turnRecord{start: in, state: "RUNNING"}
	s.turnOrder = append(s.turnOrder, in.ID)
	return nil
}
func (s *Turns) CaptureTurnAgent(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	t, ok := s.turns[id]
	if !ok {
		return nil
	}
	p := s.participants[s.sessions[t.start.SessionID].session.ParticipantID].profile
	if _, ok := s.profiles[p.AgentID]; ok {
		s.snapshots[id] = copyParticipant(p)
	}
	return nil
}
func (s *Turns) InsertTurnToken(ctx context.Context, id, digest string, deadline time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := s.turns[id]; !ok {
		return store.ErrMissing
	}
	if _, ok := s.tokens[digest]; ok {
		return store.ErrStale
	}
	s.tokens[digest] = tokenRecord{turn: id, expires: deadline}
	return nil
}
func (s *Turns) principal(k tokenRecord) (c.Principal, time.Time, error) {
	t := s.turns[k.turn]
	se := s.sessions[t.start.SessionID]
	p := s.participants[se.session.ParticipantID].profile
	o := s.objectives[p.ObjectiveID].objective
	if k.revoked || t.state != "RUNNING" || se.state != "ACTIVE" {
		return c.Principal{}, time.Time{}, store.ErrMissing
	}
	return c.Principal{TurnID: k.turn, SessionID: se.session.ID, ParticipantID: p.ID, Username: p.Username, Agent: p.Agent, AgentID: p.AgentID, AgentName: p.Name, Role: p.Role, Duty: p.Duty, ObjectiveID: p.ObjectiveID, ProjectID: o.ProjectID}, k.expires, nil
}
func (s *Turns) FindTurnToken(ctx context.Context, digest string) (c.Principal, time.Time, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return c.Principal{}, time.Time{}, err
	}
	return s.principal(s.tokens[digest])
}
func (s *Turns) FindSessionTurn(ctx context.Context, sessionID string) (c.Principal, time.Time, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return c.Principal{}, time.Time{}, err
	}
	for _, k := range s.tokens {
		if s.turns[k.turn].start.SessionID != sessionID {
			continue
		}
		if p, at, err := s.principal(k); err == nil {
			return p, at, nil
		}
	}
	return c.Principal{}, time.Time{}, store.ErrMissing
}
func (s *Turns) LiveTurnExpiration(ctx context.Context, p c.Principal) (time.Time, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return time.Time{}, err
	}
	for _, k := range s.tokens {
		q, at, err := s.principal(k)
		if err == nil && q.TurnID == p.TurnID && q.SessionID == p.SessionID && q.ParticipantID == p.ParticipantID && q.Username == p.Username && q.Duty == p.Duty && q.ObjectiveID == p.ObjectiveID {
			return at, nil
		}
	}
	return time.Time{}, store.ErrMissing
}
func (s *Turns) UpdateNativeSession(ctx context.Context, id, native string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	t := s.turns[id]
	r := s.sessions[t.start.SessionID]
	if t.state != "RUNNING" || (r.session.NativeID != "" && r.session.NativeID != native) {
		return store.ErrStale
	}
	r.session.NativeID = native
	s.sessions[r.session.ID] = r
	return nil
}
func (s *Turns) FinishTurn(ctx context.Context, in c.TurnFinish) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	t := s.turns[in.ID]
	if t.state != "RUNNING" {
		return store.ErrStale
	}
	t.state = in.State
	t.finish = in
	s.turns[in.ID] = t
	return nil
}
func (s *Turns) RevokeTurnToken(ctx context.Context, id string, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	for key, k := range s.tokens {
		if k.turn == id {
			k.revoked = true
			s.tokens[key] = k
		}
	}
	return nil
}
func (s *Turns) FailTurnSession(ctx context.Context, id string, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	t := s.turns[id]
	r := s.sessions[t.start.SessionID]
	if r.state != "ACTIVE" {
		return store.ErrStale
	}
	r.state = "FAILED"
	s.sessions[r.session.ID] = r
	return nil
}
func (s *Turns) RevokeInterruptedTokens(ctx context.Context, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	for key, k := range s.tokens {
		if s.turns[k.turn].state == "RUNNING" {
			k.revoked = true
			s.tokens[key] = k
		}
	}
	return nil
}
func (s *Turns) InterruptRunningTurns(ctx context.Context, at time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	var n int64
	for id, t := range s.turns {
		if t.state == "RUNNING" {
			t.state = "INTERRUPTED"
			t.finish = c.TurnFinish{ID: id, State: t.state, NativeError: "application stopped during the turn", EndedAt: at}
			s.turns[id] = t
			n++
		}
	}
	return n, nil
}
func (s *Turns) RecordWakeCursor(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	p, ok := s.participants[id]
	if !ok {
		return nil
	}
	for _, r := range s.messages {
		m := r.Message
		if m.ObjectiveID == p.profile.ObjectiveID && m.From != p.profile.Username && (m.To == "" || m.To == p.profile.Username) {
			p.notified = max(p.notified, m.Seq)
		}
	}
	s.participants[id] = p
	return nil
}
func (s *Turns) PendingWakeParticipants(ctx context.Context, limit int) ([]c.ParticipantRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := []c.ParticipantRecord{}
	for id, p := range s.participants {
		o := s.objectives[p.profile.ObjectiveID]
		if o.wakes >= o.objective.WakeBudget {
			continue
		}
		ready := false
		for _, se := range s.sessions {
			if se.session.ParticipantID == id && se.state == "ACTIVE" && se.session.NativeID != "" {
				ready = true
				break
			}
		}
		if !ready {
			continue
		}
		for _, r := range s.messages {
			m := r.Message
			if m.ObjectiveID == p.profile.ObjectiveID && m.Seq > p.notified && m.From != p.profile.Username && (m.To == "" || m.To == p.profile.Username) {
				out = append(out, copyParticipant(p.profile))
				break
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := s.participants[out[i].ID].created, s.participants[out[j].ID].created
		if a.Equal(b) {
			return out[i].ID < out[j].ID
		}
		return a.Before(b)
	})
	if limit >= 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
func clonePointer[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
func copyUsage(u c.TurnUsageSummary) c.TurnUsageSummary {
	u.UncachedInput = clonePointer(u.UncachedInput)
	u.CacheRead = clonePointer(u.CacheRead)
	u.CacheWrite = clonePointer(u.CacheWrite)
	u.Output = clonePointer(u.Output)
	u.Reasoning = clonePointer(u.Reasoning)
	u.CostUSD = clonePointer(u.CostUSD)
	u.PeakContext = clonePointer(u.PeakContext)
	return u
}
func (s *Turns) InsertUsage(ctx context.Context, u c.UsageRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := s.turns[u.TurnID]; !ok {
		return store.ErrMissing
	}
	for _, r := range s.usage {
		if r.TurnID == u.TurnID && r.Provider == u.Provider && r.Model == u.Model {
			return nil
		}
	}
	u.TurnUsageSummary = copyUsage(u.TurnUsageSummary)
	if u.Coverage == "" {
		u.Coverage = c.UsageCoverageComplete
	}
	s.usage = append(s.usage, u)
	return nil
}

func (s *Turns) ListSessionUsage(ctx context.Context, id, provider, model string) ([]c.UsageRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var out []c.UsageRecord
	for _, other := range s.turnOrder {
		if other == id {
			break // turns are ordered by start, so the rest of the session is later
		}
		if s.turns[other].start.SessionID != s.turns[id].start.SessionID {
			continue
		}
		for _, u := range s.usage {
			if u.TurnID == other && u.Provider == provider && u.Model == model {
				u.TurnUsageSummary = copyUsage(u.TurnUsageSummary)
				out = append(out, u)
			}
		}
	}
	return out, nil
}
func (s *Turns) FindPreviousUsage(ctx context.Context, id, provider, model string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	for i := len(s.turnOrder) - 1; i >= 0; i-- {
		other := s.turnOrder[i]
		if other == id || s.turns[other].start.SessionID != s.turns[id].start.SessionID {
			continue
		}
		for _, u := range s.usage {
			if u.TurnID == other && u.Provider == provider && u.Model == model && u.Cumulative != "" {
				return u.Cumulative, nil
			}
		}
	}
	return "", store.ErrMissing
}
func (s *Turns) ListTurns(ctx context.Context, id string, limit int) ([]c.TurnSummary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := []c.TurnSummary{}
	for key, t := range s.turns {
		se := s.sessions[t.start.SessionID].session
		p := s.participants[se.ParticipantID].profile
		if p.ObjectiveID != id {
			continue
		}
		f := t.finish
		r := c.TurnSummary{TurnID: key, SessionID: se.ID, ParticipantID: p.ID, Username: p.Username, Agent: p.Agent, AgentID: p.AgentID, Name: p.Name, Role: p.Role, Trigger: t.start.Trigger, State: t.state, StartedAt: t.start.StartedAt, ToolFailures: f.ToolFailures, NativeError: f.NativeError, FinalText: f.FinalText, NativeSessionID: se.NativeID, LogPath: f.LogPath, LogSHA256: f.LogSHA256}
		if !f.EndedAt.IsZero() {
			r.EndedAt = clonePointer(&f.EndedAt)
		}
		for _, u := range s.usage {
			if u.TurnID == key {
				r.Usage = append(r.Usage, copyUsage(u.TurnUsageSummary))
			}
		}
		sort.Slice(r.Usage, func(i, j int) bool {
			if r.Usage[i].Provider == r.Usage[j].Provider {
				return r.Usage[i].Model < r.Usage[j].Model
			}
			return r.Usage[i].Provider < r.Usage[j].Provider
		})
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].StartedAt.Equal(out[j].StartedAt) {
			return out[i].TurnID > out[j].TurnID
		}
		return out[i].StartedAt.After(out[j].StartedAt)
	})
	if limit >= 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// ObjectiveSpend aggregates every usage row of the objective.
func (s *Turns) ObjectiveSpend(ctx context.Context, id string) (c.SpendTotals, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var totals c.SpendTotals
	if err := ctx.Err(); err != nil {
		return totals, err
	}
	counted := map[string]bool{}
	for key, t := range s.turns {
		se := s.sessions[t.start.SessionID].session
		if s.participants[se.ParticipantID].profile.ObjectiveID != id {
			continue
		}
		totals.TurnsCounted++
		counted[key] = true
		if t.state != "RUNNING" {
			totals.TurnsWithoutUsage++
		}
	}
	partial := map[string]bool{}
	for _, u := range s.usage {
		if counted[u.TurnID] && u.Coverage == c.UsageCoveragePartial {
			partial[u.TurnID] = true
		}
	}
	withUsage := map[string]bool{}
	for _, u := range s.usage {
		if !counted[u.TurnID] {
			continue
		}
		if !withUsage[u.TurnID] && counted[u.TurnID] {
			withUsage[u.TurnID] = true
			// A turn with only part of its usage is still not fully measured.
			if s.turns[u.TurnID].state != "RUNNING" && !partial[u.TurnID] {
				totals.TurnsWithoutUsage--
			}
		}
		if u.CostUSD == nil {
			totals.UnreportedRecords++
			continue
		}
		totals.ReportedRecords++
		totals.CostMicroUSD += int64(math.Round(*u.CostUSD * 1e6))
	}
	return totals, nil
}
