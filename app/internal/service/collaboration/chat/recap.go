package chat

import (
	"fmt"
	"strings"

	chatapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/api"

	model "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/model"
)

// The recap restores conversational memory when a native session has to start
// fresh. It is bounded, so its cost does not grow with the history: about a
// thousand tokens by the bytes/4 estimate, sent once per native session.
const (
	maxRecapBytes        = 4000
	maxRecapMessageBytes = 1000
	maxRecapOpeningBytes = 400
)

// recap renders the stored exchanges before the current prompt, newest first
// within the budget and shown oldest first. The opening request is kept when it
// falls outside, because it usually states the goal. It returns the number of
// messages included.
func recap(messages []chatapi.Message, agentName string) (string, int) {
	var lines []string
	for _, message := range messages {
		body := strings.TrimSpace(message.Body)
		// Application replies and slash commands carry no conversation.
		if body == "" || message.Role == model.System || message.Role == model.Director && strings.HasPrefix(body, "/") {
			continue
		}
		speaker := "Director"
		if message.Role == model.Agent {
			speaker = agentName
		}
		line := speaker + ": " + truncated(body, maxRecapMessageBytes)
		if message.Error != "" {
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
	text.WriteString("--- Earlier conversation ---\n")
	text.WriteString("The previous native session has ended. This recap of the stored history is background, not a new request.\n")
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
