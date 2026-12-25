package acpclient

import (
	"bytes"
	"testing"
)

func blockKinds(blocks []Attachment, support promptSupport) []string {
	var kinds []string
	for _, block := range promptBlocks("look", blocks, support) {
		switch {
		case block.Text != nil:
			kinds = append(kinds, "text")
		case block.Image != nil:
			kinds = append(kinds, "image:"+block.Image.MimeType)
		case block.Resource != nil:
			kinds = append(kinds, "resource:"+*block.Resource.Resource.TextResourceContents.MimeType)
		case block.ResourceLink != nil:
			kinds = append(kinds, "link:"+*block.ResourceLink.MimeType)
		}
	}
	return kinds
}

func TestPromptBlocksFallBackToLinksTheAdapterAlwaysTakes(t *testing.T) {
	files := []Attachment{
		{Name: "shot.png", MimeType: "image/png", Path: "/tmp/a/shot.png", Data: []byte("png")},
		{Name: "main.go", Path: "/tmp/a/main.go", Data: []byte("package main")},
		{Name: "raw.bin", Path: "/tmp/a/raw.bin", Data: []byte{0, 1, 2}},
		{Name: "huge.png", MimeType: "image/png", Path: "/tmp/a/huge.png", Data: bytes.Repeat([]byte("x"), inlineImageLimit+1)},
		{Name: "photo.heic", MimeType: "image/heic", Path: "/tmp/a/photo.heic", Data: []byte("heic")},
	}
	cases := []struct {
		name    string
		support promptSupport
		want    []string
	}{
		{"full support", promptSupport{image: true, embedded: true}, []string{"text", "image:image/png", "resource:text/plain", "link:application/octet-stream", "link:image/png", "link:image/heic"}},
		{"text only", promptSupport{}, []string{"text", "link:image/png", "link:text/plain", "link:application/octet-stream", "link:image/png", "link:image/heic"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := blockKinds(files, tc.support)
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			}
		})
	}
}

func TestPromptBlocksWithoutTextCarryOnlyTheAttachments(t *testing.T) {
	blocks := promptBlocks("", []Attachment{{Name: "a.txt", Path: "/tmp/a.txt", Data: []byte("a")}}, promptSupport{embedded: true})
	if len(blocks) != 1 || blocks[0].Resource == nil {
		t.Fatalf("blocks %+v", blocks)
	}
	if uri := blocks[0].Resource.Resource.TextResourceContents.Uri; uri != "file:///tmp/a.txt" {
		t.Fatalf("uri %q", uri)
	}
	if blocks := promptBlocks("", nil, promptSupport{}); len(blocks) != 1 || blocks[0].Text == nil {
		t.Fatalf("an empty prompt must still be one text block: %+v", blocks)
	}
}

func TestSlashCommandNamesOnlyALeadingCommand(t *testing.T) {
	for text, want := range map[string]string{"/compact keep tests": "compact", "  /context": "context", "explain /etc": "", "": ""} {
		if got := slashCommand(text); got != want {
			t.Fatalf("slashCommand(%q) = %q, want %q", text, got, want)
		}
	}
}
