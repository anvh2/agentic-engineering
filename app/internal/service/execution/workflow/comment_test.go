package workflow

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// A Lead message is refused before any read when its body, its Lead or its
// key is malformed; delivery itself is covered by tests/execution with the
// real store (lead_message_test.go).
func TestALeadMessageIsRefusedBeforeAnyReadWhenMalformed(t *testing.T) {
	s := &service{}
	key := uuid.NewString()
	cases := []struct {
		name, lead, key, body string
		want                  error
	}{
		{"empty body", "alex", key, "   ", erp.CommentLengthInvalid},
		{"oversized body", "alex", key, strings.Repeat("x", collaborationapi.MaxMessageBytes+1), erp.CommentLengthInvalid},
		{"no Lead", " ", key, "check the limiter", erp.CommentLengthInvalid},
		{"malformed key", "alex", "not-a-uuid", "check the limiter", erp.CommentRequestInvalid},
		{"upper-case key", "alex", strings.ToUpper(key), "check the limiter", erp.CommentRequestInvalid},
	}
	for _, c := range cases {
		_, err := s.LeadMessage(context.Background(), 1, c.lead, "", c.key, c.body)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
	}
}

func TestCommentChecksumSeparatesALeadMessageFromTheSameBodyToAnotherAgent(t *testing.T) {
	toDev := commentChecksum("lead\x00alex\x00dev\x00rebase on main", 0, nil)
	toRev := commentChecksum("lead\x00alex\x00rev\x00rebase on main", 0, nil)
	if toDev == toRev || toDev != commentChecksum("lead\x00alex\x00dev\x00rebase on main", 0, nil) {
		t.Fatalf("checksums dev %q rev %q", toDev, toRev)
	}
}
