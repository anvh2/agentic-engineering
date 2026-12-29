package cli

import (
	"bytes"
	"context"
	"io/fs"
	"strings"
	"testing"
)

func runGuideArgs(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := Main(context.Background(), append([]string{"guide"}, args...), IO{Stdout: &out, Stderr: &errOut, Getenv: func(string) string { return "" }})
	return code, out.String(), errOut.String()
}

func TestGuideListsTopicsAndPrintsEachWithoutTheApplication(t *testing.T) {
	code, out, _ := runGuideArgs()
	if code != ExitOK {
		t.Fatalf("list = %d", code)
	}
	for topic := range guideTopics {
		if !strings.Contains(out, topic) {
			t.Errorf("the list has no %s:\n%s", topic, out)
		}
		code, body, stderr := runGuideArgs(topic)
		if code != ExitOK || !strings.HasPrefix(body, "# ") || stderr != "" {
			t.Errorf("guide %s = %d, %q, %q", topic, code, body[:min(len(body), 40)], stderr)
		}
	}
	if code, _, stderr := runGuideArgs("lead-anything"); code != ExitNotFound || !strings.Contains(stderr, "lead-planning") {
		t.Fatalf("unknown topic = %d, %q", code, stderr)
	}
	if code, _, _ := runGuideArgs("a", "b"); code != ExitUsage {
		t.Fatalf("two topics = %d", code)
	}
}

// Guides are read into a session's context; each stays small, and every file
// shipped is listed so none is unreachable.
func TestEveryGuideIsListedAndSmall(t *testing.T) {
	files, err := fs.Glob(guides, "guides/*.md")
	if err != nil || len(files) != len(guideTopics) {
		t.Fatalf("guide files %v, topics %d, %v", files, len(guideTopics), err)
	}
	for _, file := range files {
		body, _ := fs.ReadFile(guides, file)
		topic := strings.TrimSuffix(strings.TrimPrefix(file, "guides/"), ".md")
		if _, ok := guideTopics[topic]; !ok {
			t.Errorf("%s is not listed", file)
		}
		if len(body) > 4096 {
			t.Errorf("%s is %d bytes, want at most 4 KiB", file, len(body))
		}
	}
}

// Every role shares one playbook for finding context; the CLI and the tools
// of an execution are two ways to the same text.
func TestTheContextGuideCoversEveryRoleAndBothTools(t *testing.T) {
	_, body, _ := runGuideArgs("context-discovery")
	for _, want := range []string{
		"**Lead**", "**Architect**", "**Developer**", "**Reviewer**", "**QA**",
		"search_context", "read_context", "antra documents search", "antra documents get", "antra repo map", "antra repo nav",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the guide does not name %s", want)
		}
	}
}
