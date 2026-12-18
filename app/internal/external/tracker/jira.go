package tracker

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	api "github.com/anvh2/agentic-engineering/app/api/work"
)

type status struct {
	Name           string
	StatusCategory struct{ Key string }
}

func (s status) category() string {
	return map[string]string{"new": "TODO", "indeterminate": "IN_PROGRESS", "done": "DONE"}[s.StatusCategory.Key]
}

type node struct {
	Type    string
	Text    string
	Marks   []json.RawMessage
	Attrs   json.RawMessage
	Content []node
}

func (n node) plain(depth int) (string, bool) {
	if depth > 32 {
		return "[nested content]", true
	}
	rich := len(n.Marks) != 0 || len(n.Attrs) != 0
	switch n.Type {
	case "text":
		return n.Text, rich
	case "doc", "paragraph":
	case "hardBreak":
		return "\n", true
	default:
		rich = true
		if len(n.Content) == 0 {
			return "[" + n.Type + "]", true
		}
	}
	lines := make([]string, 0, len(n.Content))
	for _, child := range n.Content {
		text, styled := child.plain(depth + 1)
		lines = append(lines, text)
		rich = rich || styled
	}
	if n.Type == "paragraph" {
		return strings.Join(lines, ""), rich
	}
	return strings.Join(lines, "\n"), rich
}

func document(text string) any {
	if text == "" {
		return nil
	}
	var content []any
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		p := map[string]any{"type": "paragraph"}
		if line != "" {
			p["content"] = []any{map[string]string{"type": "text", "text": line}}
		}
		content = append(content, p)
	}
	return map[string]any{"version": 1, "type": "doc", "content": content}
}

func jiraIssue(data []byte, site string) (api.RemoteIssue, error) {
	var item struct {
		ID     string
		Key    string
		Fields struct {
			Summary     string
			Description *node
			Status      status
			Priority    struct{ Name string }
		}
	}
	if json.Unmarshal(data, &item) != nil || item.ID == "" || !jiraRef.MatchString(item.Key) || item.Fields.Status.category() == "" {
		return api.RemoteIssue{}, errors.New("invalid Jira issue or unknown status category")
	}
	priority := map[string]string{"highest": "URGENT", "high": "HIGH", "medium": "MEDIUM", "low": "LOW", "lowest": "LOWEST"}[strings.ToLower(item.Fields.Priority.Name)]
	if priority == "" {
		priority = "NO_PRIORITY"
	}
	remote := api.RemoteIssue{
		Identity:  "jira:" + site + ":" + item.ID,
		Reference: item.Key,
		Title:     item.Fields.Summary,
		Status:    item.Fields.Status.Name,
		Category:  item.Fields.Status.category(),
		Priority:  priority,
	}
	if item.Fields.Description != nil {
		remote.Description, remote.RichText = item.Fields.Description.plain(0)
	}
	return remote, nil
}

func (c *Client) Transitions(ctx context.Context, ref string) ([]api.Transition, error) {
	base, err := c.endpoint("Jira", ref)
	if err != nil {
		return nil, err
	}
	data, err := c.send(ctx, http.MethodGet, base+"/transitions", nil)
	if err != nil {
		return nil, err
	}
	var result struct {
		Transitions []struct {
			ID   string
			Name string
			To   status
		}
	}
	if json.Unmarshal(data, &result) != nil {
		return nil, errors.New("invalid Jira transitions")
	}
	var options []api.Transition
	for _, t := range result.Transitions {
		if t.ID != "" && t.To.category() != "" {
			options = append(options, api.Transition{
				ID:       t.ID,
				Name:     t.Name,
				Target:   t.To.Name,
				Category: t.To.category(),
			})
		}
	}
	return options, nil
}
