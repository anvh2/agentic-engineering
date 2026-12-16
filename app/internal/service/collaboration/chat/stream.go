package chat

import (
	"bytes"
	"encoding/json"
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

func (s *chatStream) activity(message string) {
	if s.emit != nil {
		s.emit("activity", message)
	}
}

func (s *chatStream) permission(card permissionCard) {
	if s.emit == nil {
		return
	}
	body, err := json.Marshal(card)
	if err == nil {
		s.emit("permission", string(body))
	}
}
