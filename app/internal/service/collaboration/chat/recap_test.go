package chat

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func said(sender models.SenderType, body string) models.Message {
	return models.Message{SenderType: sender, Content: body}
}

func TestRecap(t *testing.T) {
	t.Run("nothing to remember", func(t *testing.T) {
		history := []models.Message{said(models.SenderTypeHuman, "/help"), said(models.SenderTypeSystem, "commands"), said(models.SenderTypeAgent, "  ")}
		if text, count := recap(history, "Emma"); text != "" || count != 0 {
			t.Fatalf("recap = %q (%d)", text, count)
		}
	})

	t.Run("short history is kept whole and in order", func(t *testing.T) {
		stopped := said(models.SenderTypeAgent, "It listens on")
		stopped.Metadata.Error = "prompt cancelled or timed out"
		history := []models.Message{
			said(models.SenderTypeHuman, "Which port?"),
			said(models.SenderTypeSystem, "ignored"),
			stopped,
		}
		text, count := recap(history, "Emma")
		if count != 2 || !strings.Contains(text, "Director: Which port?\nEmma: It listens on [this reply did not finish]\n") ||
			strings.Contains(text, "ignored") || strings.Contains(text, "omitted") {
			t.Fatalf("recap = %q (%d)", text, count)
		}
	})

	t.Run("long history stays within budget and keeps the goal and the latest", func(t *testing.T) {
		history := []models.Message{said(models.SenderTypeHuman, "GOAL add rate limiting")}
		for i := range 200 {
			history = append(history, said(models.SenderTypeHuman, fmt.Sprintf("question %d %s", i, strings.Repeat("é", 400))),
				said(models.SenderTypeAgent, fmt.Sprintf("answer %d %s", i, strings.Repeat("x", 3000))))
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
