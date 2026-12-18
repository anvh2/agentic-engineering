package tracker

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	api "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTrackerBoundaries(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	client, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"a/..#1", "a/b#0", "abc.com/foo/bar#1", "a/b#2?token=bad"} {
		if _, err := client.endpoint("GitHub", ref); err == nil {
			t.Fatal(ref)
		}
	}
	if _, err := githubIssue([]byte(`{"pull_request":{},"id":123,"state":"open"}`), "a/b#2"); err == nil {
		t.Fatal("accepted a pull request")
	}
	if _, err := client.endpoint("Jira", "ABC-1"); err == nil {
		t.Fatal("missing configuration")
	}
	client.config.JiraSite = "tenant.atlassian.net@evil.example"
	client.config.JiraEmail, client.config.JiraToken = "test@example.org", "unused"
	if _, err := client.endpoint("Jira", "ABC-1"); err == nil {
		t.Fatal("unexpected host")
	}
	for _, code := range []int{302, 400, 401, 403, 404, 409, 410, 412, 422, 429, 500} {
		client.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: code,
				Body:       io.NopCloser(strings.NewReader("sensitive")),
			}, nil
		})
		_, err := client.Read(context.Background(), "GitHub", "a/b#2")
		if err == nil || strings.Contains(err.Error(), "sensitive") {
			t.Fatalf("HTTP %d = %v", code, err)
		}
	}
}

func TestPublishSeparatesStatusFromText(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	client, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	client.config.GitHubToken = "unused"
	client.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
		data, err := io.ReadAll(r.Body)
		if err != nil || r.Method != http.MethodPatch || r.URL.Path != "/repos/a/b/issues/2" || strings.TrimSpace(string(data)) != `{"state":"closed"}` {
			t.Fatalf("request = %s %s %s, %v", r.Method, r.URL.Path, data, err)
		}
		return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
	})
	req := api.SyncRequest{
		Provider:  "GitHub",
		Reference: "a/b#2",
		Action:    "status",
	}
	local := models.Issue{
		Title:  "must stay local",
		Status: models.IssueStatusDone,
	}
	if err := client.Publish(context.Background(), req, api.RemoteIssue{Status: "open"}, local); err != nil {
		t.Fatal(err)
	}
}

func TestJiraMapping(t *testing.T) {
	item, err := jiraIssue([]byte(`{"id":"1","key":"ENG-9","fields":{"summary":"Fix","priority":{"name":"Highest"},"status":{"name":"Resolved","statusCategory":{"key":"done"}},"description":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"link","marks":[{"type":"link"}]}]}]}}}`), "team.atlassian.net")
	if err != nil || item.Description != "link" || !item.RichText || item.Category != "DONE" || item.Priority != "URGENT" {
		t.Fatalf("%+v %v", item, err)
	}
	if matches(models.IssueStatusTodo, item.Category) || !matches(models.IssueStatusInReview, "IN_PROGRESS") {
		t.Fatal("invalid workflow mapping")
	}
	data, err := json.Marshal(document("one\n\ntwo"))
	var doc node
	if err != nil || json.Unmarshal(data, &doc) != nil {
		t.Fatal("could not encode Jira document")
	}
	if text, styled := doc.plain(0); text != "one\n\ntwo" || styled {
		t.Fatal(text, styled)
	}
}
