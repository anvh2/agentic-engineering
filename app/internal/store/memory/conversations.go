package memory

import (
	"context"
	"sort"

	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// visibleConversation returns the issue's messages, oldest first, with the
// attribution recorded when each message was written.
func (s *Collaboration) visibleConversation(issueUID string) []store.ConversationMessage {
	var result []store.ConversationMessage
	for _, record := range s.messages {
		m := record.Message
		origin, owned := s.origins[m.Seq]
		if !owned || origin.issueUID != issueUID {
			continue
		}
		out := store.ConversationMessage{Seq: m.Seq, Attempt: origin.attempt, From: m.From, To: m.To, Body: m.Body, At: m.CreatedAt}
		if m.From == directorUsername {
			out.RequestID = record.Key
			for _, d := range s.deliveries[m.Seq] {
				out.Deliveries = append(out.Deliveries, d)
			}
			sort.Slice(out.Deliveries, func(i, j int) bool { return out.Deliveries[i].Recipient < out.Deliveries[j].Recipient })
		}
		for _, p := range s.participants {
			if p.profile.ObjectiveID == m.ObjectiveID && p.profile.Username == m.From {
				out.FromName, out.FromHarness, out.FromDuty = p.profile.Name, p.profile.Agent, string(p.profile.Duty)
			}
		}
		result = append(result, out)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Seq < result[j].Seq })
	return result
}

func (s *Collaboration) ConversationMessages(ctx context.Context, q store.ConversationQuery) (store.ConversationPage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return store.ConversationPage{}, err
	}
	var matched []store.ConversationMessage
	for _, m := range s.visibleConversation(q.IssueUID) {
		if (q.Attempt == 0 || m.Attempt == q.Attempt) && (q.BeforeSeq == 0 || m.Seq < q.BeforeSeq) {
			matched = append(matched, m)
		}
	}
	page := store.ConversationPage{HasMore: len(matched) > q.Limit}
	if page.HasMore {
		matched = matched[len(matched)-q.Limit:]
	}
	page.Messages = matched
	return page, nil
}

func (s *Collaboration) ConversationAttempts(ctx context.Context, issueUID string) ([]store.ConversationAttempt, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	byAttempt := map[int]*store.ConversationAttempt{}
	for _, m := range s.visibleConversation(issueUID) {
		a := byAttempt[m.Attempt]
		if a == nil {
			a = &store.ConversationAttempt{Attempt: m.Attempt}
			byAttempt[m.Attempt] = a
		}
		a.Messages++
		a.LastSeq = max(a.LastSeq, m.Seq)
	}
	var result []store.ConversationAttempt
	for _, a := range byAttempt {
		result = append(result, *a)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Attempt < result[j].Attempt })
	return result, nil
}

func (s *Collaboration) SaveMessageDeliveries(ctx context.Context, deliveries []store.MessageDelivery) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, d := range deliveries {
		if s.deliveries[d.MessageSeq] == nil {
			s.deliveries[d.MessageSeq] = map[string]store.MessageDelivery{}
		}
		s.deliveries[d.MessageSeq][d.Recipient] = d
	}
	return nil
}
