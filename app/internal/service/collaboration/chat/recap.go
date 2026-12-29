package chat

import (
	"fmt"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

const (
	maxRecapBytes        = 3000
	maxRecapMessageBytes = 1000
	maxRecapOpeningBytes = 400
)

func recap(messages []models.Message, agentName string) (string, int) {
	body, count := recapBody(messages, agentName)
	if body == "" {
		return "", 0
	}
	return "--- Earlier conversation ---\n" +
		"The previous native session has ended. This recap of the stored history is background, not a new request.\n" + body, count
}

// recapBody is the stored history as speaker lines within the recap budget:
// the opening message, a count of what was left out, then the latest ones.
// It also returns how many messages it carries.
func recapBody(messages []models.Message, agentName string) (string, int) {
	var lines []string
	for _, message := range messages {
		body := strings.TrimSpace(message.Content)
		if body == "" || message.SenderType == models.SenderTypeSystem || message.SenderType == models.SenderTypeHuman && strings.HasPrefix(body, "/") {
			continue
		}
		speaker := "Director"
		if message.SenderType == models.SenderTypeAgent {
			speaker = agentName
		}
		line := speaker + ": " + truncated(body, maxRecapMessageBytes)
		if message.Metadata.Error != "" {
			line += " [this reply did not finish]"
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return "", 0
	}
	first, size := len(lines), 0
	for first > 0 && size+len(lines[first-1]) <= maxRecapBytes-maxRecapOpeningBytes {
		first--
		size += len(lines[first])
	}
	kept := lines[first:]
	omitted := first
	var text strings.Builder
	if omitted > 0 {
		text.WriteString(truncated(lines[0], maxRecapOpeningBytes) + "\n")
		omitted--
		if omitted > 0 {
			fmt.Fprintf(&text, "(%d earlier messages omitted; ask the Director if you need them)\n", omitted)
		}
	}
	text.WriteString(strings.Join(kept, "\n"))
	text.WriteString("\n")
	return text.String(), len(lines) - omitted
}

func truncated(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return strings.ToValidUTF8(text[:limit], "") + "…"
}
