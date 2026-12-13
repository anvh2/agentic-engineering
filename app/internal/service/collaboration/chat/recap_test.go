package chat

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	chatapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/api"

	model "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/model"
)

func said(role model.Role, body string) chatapi.Message {
	return chatapi.Message{Role: role, Body: body}
}

func TestRecap(t *testing.T) {
	t.Run("nothing to remember", func(t *testing.T) {
		history := []chatapi.Message{said(model.Director, "/help"), said(model.System, "commands"), said(model.Agent, "  ")}
		if text, count := recap(history, "Emma"); text != "" || count != 0 {
			t.Fatalf("recap = %q (%d)", text, count)
		}
	})

	t.Run("short history is kept whole and in order", func(t *testing.T) {
		stopped := said(model.Agent, "It listens on")
		stopped.Error = "prompt cancelled or timed out"
		history := []chatapi.Message{
			said(model.Director, "Which port?"),
			said(model.System, "ignored"),
			stopped,
		}
		text, count := recap(history, "Emma")
		if count != 2 || !strings.Contains(text, "Director: Which port?\nEmma: It listens on [this reply did not finish]\n") ||
			strings.Contains(text, "ignored") || strings.Contains(text, "omitted") {
			t.Fatalf("recap = %q (%d)", text, count)
		}
	})

	t.Run("long history stays within budget and keeps the goal and the latest", func(t *testing.T) {
		history := []chatapi.Message{said(model.Director, "GOAL add rate limiting")}
		for i := range 200 {
			history = append(history, said(model.Director, fmt.Sprintf("question %d %s", i, strings.Repeat("é", 400))),
				said(model.Agent, fmt.Sprintf("answer %d %s", i, strings.Repeat("x", 3000))))
		}
		text, count := recap(history, "Emma")
		if len(text) > maxRecapBytes+300 || !utf8.ValidString(text) {
			t.Fatalf("recap is %d bytes", len(text))
		}
		if !strings.Contains(text, "GOAL add rate limiting") || !strings.Contains(text, "answer 199 ") ||
			!strings.Contains(text, "earlier messages omitted") || strings.Contains(text, "question 0 ") {
			t.Fatalf("recap = %.300q", text)
		}
		if count < 2 || count >= len(history) {
			t.Fatalf("count = %d of %d", count, len(history))
		}
	})
}
