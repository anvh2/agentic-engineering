package chat

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"strings"
	"testing"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	acp "github.com/coder/acp-go-sdk"
	"github.com/go-logr/logr"
)

func encoded(text string) string { return base64.StdEncoding.EncodeToString([]byte(text)) }

func TestSaveAttachmentsKeepsEachFileUnderASafeName(t *testing.T) {
	h := New(Config{CacheDir: t.TempDir()}, logr.Discard(), &scriptedACP{}, knowledge.BuildKnowledgeContext).(*service)
	files, saved, err := h.saveAttachments(7, []api.ChatAttachment{
		{Name: "../../etc/passwd", MimeType: "text/plain", Data: encoded("a")},
		{Name: "passwd", Data: encoded("b")},
		{Name: "", MimeType: "image/png", Data: encoded("c")},
	})
	if err != nil {
		t.Fatal(err)
	}
	names := []string{saved[0].Name, saved[1].Name, saved[2].Name}
	if names[0] != "passwd" || names[1] != "passwd-2" || names[2] != "attachment-3" {
		t.Fatalf("names %v", names)
	}
	for i, file := range files {
		if !strings.HasPrefix(file.Path, h.cfg.CacheDir) || file.Path != saved[i].Path {
			t.Fatalf("file %d saved at %q", i, file.Path)
		}
		data, err := os.ReadFile(file.Path)
		if err != nil || string(data) != string(file.Data) || saved[i].Size != int64(len(data)) {
			t.Fatalf("file %d: %q %v", i, data, err)
		}
	}
	if files[2].MimeType != "image/png" || saved[0].MimeType != "text/plain" {
		t.Fatalf("declared types were not kept: %+v %+v", files[2], saved[0])
	}
}

func TestSaveAttachmentsRefusesWhatItCannotSend(t *testing.T) {
	h := New(Config{CacheDir: t.TempDir()}, logr.Discard(), &scriptedACP{}, knowledge.BuildKnowledgeContext).(*service)
	many := make([]api.ChatAttachment, maxAttachments+1)
	for i := range many {
		many[i] = api.ChatAttachment{Name: "a.txt", Data: encoded("a")}
	}
	huge := strings.Repeat("A", base64.StdEncoding.EncodedLen(maxAttachmentBytes+1))
	cases := map[string][]api.ChatAttachment{
		"too many":    many,
		"not base64":  {{Name: "a.txt", Data: "%%%"}},
		"one too big": {{Name: "big.bin", Data: huge}},
	}
	for name, list := range cases {
		t.Run(name, func(t *testing.T) {
			if _, _, err := h.saveAttachments(1, list); err == nil {
				t.Fatal("accepted")
			}
		})
	}
	entries, err := os.ReadDir(h.cfg.CacheDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("a refused message left files behind: %v %v", entries, err)
	}
}

func TestSessionCommandsKeepNameDescriptionAndHint(t *testing.T) {
	commands := sessionCommands([]acpclient.Command{
		{Name: "compact", Description: "Compact the conversation", Input: &acp.AvailableCommandInput{Unstructured: &acp.UnstructuredCommandInput{Hint: "instructions"}}},
		{Name: ""},
		{Name: "context", Description: "Show context"},
	})
	if len(commands) != 2 || commands[0] != (models.SessionCommand{Name: "compact", Description: "Compact the conversation", Hint: "instructions"}) || commands[1].Name != "context" {
		t.Fatalf("commands %+v", commands)
	}
}

type steeringACP struct {
	scriptedACP
	scope string
	text  string
	files []acpclient.Attachment
	err   error
}

func (s *steeringACP) Steer(scope, text string, files []acpclient.Attachment) error {
	s.scope, s.text, s.files = scope, text, files
	return s.err
}

func TestSteerAgentPromptSendsIntoTheRunningTurnAndRecordsIt(t *testing.T) {
	pool := &steeringACP{}
	h := New(Config{CacheDir: t.TempDir()}, logr.Discard(), pool, knowledge.BuildKnowledgeContext).(*service)
	history := &memoryHistory{}
	h.UseHistory(history)
	key := api.ChatKey{AgentID: 3, ProjectID: 2, ConversationID: 9}
	ctx := context.Background()
	if err := h.SteerAgentPrompt(ctx, key, "also check tests", nil, nil); !errors.Is(err, errNoLiveTurn) {
		t.Fatalf("no turn runs, so the message must wait for its own: %v", err)
	}
	if !h.markBusy(key.ConversationID) {
		t.Fatal("conversation already busy")
	}
	defer h.releaseBusy(key.ConversationID)
	err := h.SteerAgentPrompt(ctx, key, "also check tests", []api.ChatAttachment{{Name: "log.txt", Data: encoded("panic")}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if pool.scope != approvalScope(key) || pool.text != "also check tests" || len(pool.files) != 1 || string(pool.files[0].Data) != "panic" {
		t.Fatalf("steered %q %q %+v", pool.scope, pool.text, pool.files)
	}
	if len(history.messages) != 1 {
		t.Fatalf("recorded %d messages", len(history.messages))
	}
	stored := history.messages[0]
	if stored.SenderType != models.SenderTypeHuman || stored.Content != "also check tests" || !stored.Metadata.Steered || len(stored.Metadata.Attachments) != 1 || stored.Metadata.Attachments[0].Name != "log.txt" {
		t.Fatalf("stored %+v", stored)
	}

	pool.err = acpclient.ErrSteeringUnsupported
	if err := h.SteerAgentPrompt(ctx, key, "more", nil, nil); !errors.Is(err, errSteeringUnsupported) {
		t.Fatalf("an adapter that cannot take it: %v", err)
	}
	if len(history.messages) != 1 {
		t.Fatal("a message the agent did not take must not be recorded as sent")
	}
	if err := h.SteerAgentPrompt(ctx, api.ChatKey{AgentID: 3}, "more", nil, nil); err == nil {
		t.Fatal("a steer must name its conversation")
	}
}

func TestSteerAgentPromptNeedsAnACPThatSteers(t *testing.T) {
	h := New(Config{}, logr.Discard(), &scriptedACP{}, knowledge.BuildKnowledgeContext).(*service)
	h.UseHistory(&memoryHistory{})
	h.markBusy(4)
	if err := h.SteerAgentPrompt(context.Background(), api.ChatKey{AgentID: 1, ConversationID: 4}, "more", nil, nil); !errors.Is(err, errSteeringUnsupported) {
		t.Fatalf("got %v", err)
	}
}
