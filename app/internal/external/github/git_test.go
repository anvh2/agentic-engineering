package github

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestParseKnowledgeGitHubURL(t *testing.T) {
	cases := []struct{ url, repository, ref string }{
		{
			"https://github.com/anvh2/engineering-knowledge",
			"https://github.com/anvh2/engineering-knowledge",
			"main",
		},
		{
			"https://github.com/anvh2/engineering-knowledge/tree/calibrate/go-backend-2026-11",
			"https://github.com/anvh2/engineering-knowledge",
			"calibrate/go-backend-2026-11",
		},
		{
			"https://github.com/owner/repo/releases/tag/v1.2.3",
			"https://github.com/owner/repo",
			"v1.2.3",
		},
	}
	for _, tc := range cases {
		repository, ref, err := ParseURL(tc.url)
		if err != nil || repository != tc.repository || ref != tc.ref {
			t.Errorf("%q: repository=%q ref=%q err=%v", tc.url, repository, ref, err)
		}
	}
	for _, u := range []string{
		"https://evil.example/owner/repo",
		"https://github.com/owner/repo/tree/../../evil",
		"https://github.com/owner/repo?foo=bar",
		"https://github.com/owner/repo/blob/main/README.md",
	} {
		if _, _, err := ParseURL(u); err == nil {
			t.Errorf("accepted unsafe URL %q", u)
		}
	}
}

func TestCheckoutSizeStopsAtTheQuota(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a", "b", "c"} {
		if err := os.WriteFile(filepath.Join(dir, name), make([]byte, 1000), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if size, err := checkoutSize(context.Background(), dir, 3000); err != nil || size != 3000 {
		t.Fatalf("within the quota: %d %v", size, err)
	}
	if _, err := checkoutSize(context.Background(), dir, 2999); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("over the quota: %v", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := checkoutSize(cancelled, dir, 1<<20); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled walk: %v", err)
	}
}
