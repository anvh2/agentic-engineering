package chat

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// Bounds for the files one message carries.
const (
	maxAttachments      = 10
	maxAttachmentBytes  = 20 << 20
	maxAttachmentsBytes = 40 << 20
	maxAttachmentName   = 120
)

// saveAttachments decodes the files sent with one message and saves them in
// a directory of their own, so the agent can open them with its tools and
// the conversation keeps where they are.
func (h *service) saveAttachments(agentID int64, list []api.ChatAttachment) ([]acpclient.Attachment, []models.MessageAttachment, error) {
	if len(list) == 0 {
		return nil, nil, nil
	}
	if len(list) > maxAttachments {
		return nil, nil, erp.Invalidf("attach at most %d files to one message", maxAttachments)
	}
	decoded := make([][]byte, len(list))
	total := 0
	for i, file := range list {
		if base64.StdEncoding.DecodedLen(len(file.Data)) > maxAttachmentBytes+3 {
			return nil, nil, erp.Invalidf("%s is larger than %d MB", attachmentName(file.Name, i), maxAttachmentBytes>>20)
		}
		data, err := base64.StdEncoding.DecodeString(file.Data)
		if err != nil {
			return nil, nil, erp.Invalidf("%s could not be read", attachmentName(file.Name, i))
		}
		if len(data) > maxAttachmentBytes {
			return nil, nil, erp.Invalidf("%s is larger than %d MB", attachmentName(file.Name, i), maxAttachmentBytes>>20)
		}
		if total += len(data); total > maxAttachmentsBytes {
			return nil, nil, erp.Invalidf("the attachments together are larger than %d MB", maxAttachmentsBytes>>20)
		}
		decoded[i] = data
	}
	base := h.cfg.CacheDir
	if base == "" {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "chat-attachments", strconv.FormatInt(agentID, 10), strconv.FormatInt(time.Now().UnixNano(), 36))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, fmt.Errorf("create the attachment directory: %w", err)
	}
	files := make([]acpclient.Attachment, 0, len(list))
	saved := make([]models.MessageAttachment, 0, len(list))
	used := map[string]bool{}
	for i, file := range list {
		name := uniqueName(attachmentName(file.Name, i), used)
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, decoded[i], 0o600); err != nil {
			return nil, nil, errors.Join(fmt.Errorf("save %s: %w", name, err), os.RemoveAll(dir))
		}
		mimeType := strings.TrimSpace(file.MimeType)
		files = append(files, acpclient.Attachment{Name: name, MimeType: mimeType, Path: path, Data: decoded[i]})
		saved = append(saved, models.MessageAttachment{Name: name, MimeType: mimeType, Size: int64(len(decoded[i])), Path: path})
	}
	return files, saved, nil
}

// attachmentName keeps the base name of a file, without path separators or
// control characters, and names an unnamed one by its position.
func attachmentName(name string, index int) string {
	name = filepath.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '/' || r == ':' {
			return '_'
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." {
		name = fmt.Sprintf("attachment-%d", index+1)
	}
	if runes := []rune(name); len(runes) > maxAttachmentName {
		ext := filepath.Ext(name)
		if len([]rune(ext)) > 16 {
			ext = ""
		}
		name = string(runes[:maxAttachmentName-len([]rune(ext))]) + ext
	}
	return name
}

func uniqueName(name string, used map[string]bool) string {
	candidate := name
	for n := 2; used[strings.ToLower(candidate)]; n++ {
		ext := filepath.Ext(name)
		candidate = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(name, ext), n, ext)
	}
	used[strings.ToLower(candidate)] = true
	return candidate
}

// question is the Owner's message as it is stored, with the files sent with
// it.
func question(prompt string, attachments ...models.MessageAttachment) api.ChatEntry {
	return questionWith(prompt, models.MessageMetadata{Attachments: attachments})
}

// questionWith is the Owner's message with its metadata: attachments and the
// plan-event notes it carried (ADR-024).
func questionWith(prompt string, meta models.MessageMetadata) api.ChatEntry {
	return api.ChatEntry{Message: models.Message{
		Type:       models.MessageTypeText,
		SenderType: models.SenderTypeHuman,
		Sender:     models.UsernameHuman,
		Content:    prompt,
		Metadata:   meta,
	}}
}

// sessionCommands keeps the commands a native session listed.
func sessionCommands(commands []acpclient.Command) []models.SessionCommand {
	if len(commands) == 0 {
		return nil
	}
	kept := make([]models.SessionCommand, 0, len(commands))
	for _, command := range commands {
		if command.Name == "" {
			continue
		}
		entry := models.SessionCommand{Name: command.Name, Description: command.Description}
		if command.Input != nil && command.Input.Unstructured != nil {
			entry.Hint = command.Input.Unstructured.Hint
		}
		kept = append(kept, entry)
	}
	return kept
}
