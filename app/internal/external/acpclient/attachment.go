package acpclient

import (
	"bytes"
	"encoding/base64"
	"mime"
	"net/url"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/coder/acp-go-sdk"
)

// Attachment is a file the Owner added to a chat message. Path is where
// Antra saved it, so an agent can open it with its own tools; Data is its
// content.
type Attachment struct {
	Name     string
	MimeType string
	Path     string
	Data     []byte
}

// Limits for sending an attachment inline instead of as a link to its file.
const (
	inlineImageLimit = 5 << 20
	inlineTextLimit  = 256 << 10
)

// promptSupport is what the adapter said, at initialize, that a prompt may
// carry besides text.
type promptSupport struct {
	image    bool
	embedded bool
}

// promptBlocks builds the prompt: the text, then one block per attachment.
// An image goes inline when the adapter takes images, a text file is embedded
// when it takes embedded context, and anything else (or anything too large)
// is a resource link to the saved file, which every ACP agent accepts.
func promptBlocks(text string, attachments []Attachment, support promptSupport) []acp.ContentBlock {
	blocks := make([]acp.ContentBlock, 0, 1+len(attachments))
	if text != "" || len(attachments) == 0 {
		blocks = append(blocks, acp.TextBlock(text))
	}
	for _, a := range attachments {
		blocks = append(blocks, attachmentBlock(a, support))
	}
	return blocks
}

func attachmentBlock(a Attachment, support promptSupport) acp.ContentBlock {
	kind := attachmentMime(a)
	uri := fileURI(a.Path)
	switch {
	case support.image && isInlineImage(kind) && len(a.Data) > 0 && len(a.Data) <= inlineImageLimit:
		return acp.ImageBlock(base64.StdEncoding.EncodeToString(a.Data), kind)
	case support.embedded && uri != "" && isText(kind, a.Data) && len(a.Data) <= inlineTextLimit:
		return acp.ResourceBlock(acp.EmbeddedResourceResource{TextResourceContents: &acp.TextResourceContents{
			Uri:      uri,
			MimeType: &kind,
			Text:     string(a.Data),
		}})
	}
	link := acp.ResourceLinkBlock(a.Name, uri)
	size := len(a.Data)
	link.ResourceLink.MimeType = &kind
	link.ResourceLink.Size = &size
	return link
}

// attachmentMime is the declared type, or the one the file name implies.
func attachmentMime(a Attachment) string {
	kind := strings.TrimSpace(strings.ToLower(a.MimeType))
	if parsed, _, err := mime.ParseMediaType(kind); err == nil {
		kind = parsed
	}
	if kind == "" || kind == "application/octet-stream" {
		if guessed := mime.TypeByExtension(strings.ToLower(filepath.Ext(a.Name))); guessed != "" {
			if parsed, _, err := mime.ParseMediaType(guessed); err == nil {
				return parsed
			}
		}
	}
	if kind == "" || kind == "application/octet-stream" {
		// A file of unknown type that reads as text is sent as text.
		if len(a.Data) > 0 && utf8.Valid(a.Data) && !bytes.ContainsRune(a.Data, 0) {
			return "text/plain"
		}
		return "application/octet-stream"
	}
	return kind
}

// isInlineImage names the image types model providers accept inline.
func isInlineImage(kind string) bool {
	switch kind {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return true
	}
	return false
}

func isText(kind string, data []byte) bool {
	if strings.HasPrefix(kind, "text/") {
		return utf8.Valid(data)
	}
	switch kind {
	case "application/json", "application/xml", "application/yaml", "application/x-yaml", "application/toml", "application/javascript", "application/x-sh":
		return utf8.Valid(data)
	}
	return false
}

func fileURI(path string) string {
	if path == "" {
		return ""
	}
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}
