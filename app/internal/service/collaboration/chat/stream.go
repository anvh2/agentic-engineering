package chat

import (
	"bytes"
	"encoding/json"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
)

type chatStream struct {
	name   string
	emit   func(string, string)
	answer bytes.Buffer
}

func (s *chatStream) text(body string) {
	if body == "" {
		return
	}
	s.answer.WriteString(body)
	if s.emit != nil {
		s.emit("text", body)
	}
}

func (s *chatStream) tool(id, label, status, output string) {
	if s.emit == nil || id == "" {
		return
	}
	if len(output) > 4096 {
		output = output[:4096] + " …"
	}
	body, err := json.Marshal(map[string]string{"id": id, "label": label, "status": status, "output": output})
	if err == nil {
		s.emit("tool", string(body))
	}
}

// permission streams a live approval request, or its resolution, to the
// conversation that raised it.
func (s *chatStream) permission(request *acpclient.PermissionRequest, resolved *acpclient.PermissionResolution) {
	if s.emit == nil {
		return
	}
	kind, value := "permission", any(request)
	if request == nil {
		kind, value = "permission-resolved", any(resolved)
	}
	if value == nil || (request == nil && resolved == nil) {
		return
	}
	if body, err := json.Marshal(value); err == nil {
		s.emit(kind, string(body))
	}
}

// decision streams a live Decision form, or its resolution, to the
// conversation that raised it.
func (s *chatStream) decision(request *acpclient.DecisionRequest, resolved *acpclient.DecisionResolution) {
	if s.emit == nil {
		return
	}
	var kind string
	var value any
	switch {
	case request != nil:
		kind, value = "decision", request
	case resolved != nil:
		kind, value = "decision-resolved", resolved
	default:
		return
	}
	if body, err := json.Marshal(value); err == nil {
		s.emit(kind, string(body))
	}
}

func (s *chatStream) activity(message string) {
	if s.emit != nil {
		s.emit("activity", message)
	}
}
