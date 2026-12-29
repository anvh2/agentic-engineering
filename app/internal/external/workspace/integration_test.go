package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindIntegrated(t *testing.T) {
	commit := func(f fixture, message string) {
		f.git("-c", "user.name=Fixture", "-c", "user.email=test@localhost", "commit", "--quiet", "-m", message)
	}
	write := func(t *testing.T, f fixture, name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(f.dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		f.git("add", name)
	}
	tests := []struct {
		name    string
		prepare func(t *testing.T, f fixture)
		want    bool
	}{
		{name: "nothing integrated", prepare: func(*testing.T, fixture) {}},
		{name: "squashed", want: true, prepare: func(_ *testing.T, f fixture) {
			f.git("cherry-pick", "--no-commit", f.reviewed.Snapshot)
			commit(f, "squash")
		}},
		{name: "squashed, then unrelated work", want: true, prepare: func(t *testing.T, f fixture) {
			f.git("cherry-pick", "--no-commit", f.reviewed.Snapshot)
			commit(f, "squash")
			write(t, f, "other.txt", "other\n")
			commit(f, "other")
		}},
		{name: "one file left out", prepare: func(t *testing.T, f fixture) {
			write(t, f, "app.txt", "one\ntwo\n")
			commit(f, "partial")
		}},
		{name: "integrated with a different result", prepare: func(t *testing.T, f fixture) {
			write(t, f, "app.txt", "one\nchanged\n")
			write(t, f, "feature.txt", "feature\n")
			commit(f, "edited")
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			f := newFixture(t)
			test.prepare(t, f)
			before := f.checkoutState()
			found, integrated, err := FindIntegrated(context.Background(), f.dir, f.reviewed.Snapshot, "main", "")
			if err != nil || integrated != test.want || found != f.git("rev-parse", "main") {
				t.Fatalf("commit %s, integrated %v, error %v; want %v", found, integrated, err, test.want)
			}
			if f.checkoutState() != before {
				t.Fatal("the check changed the repository")
			}
		})
	}
}

func TestFindIntegratedAtAnEarlierCommit(t *testing.T) {
	f := newFixture(t)
	identity := []string{"-c", "user.name=Fixture", "-c", "user.email=test@localhost"}
	f.git("cherry-pick", "--no-commit", f.reviewed.Snapshot)
	f.git(append(identity, "commit", "--quiet", "-m", "squash")...)
	squash := f.git("rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(f.dir, "app.txt"), []byte("rewritten\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.git(append(identity, "commit", "--quiet", "-am", "rewrite")...)

	if _, integrated, err := FindIntegrated(context.Background(), f.dir, f.reviewed.Snapshot, "main", ""); err != nil || integrated {
		t.Fatalf("the tip rewrote the change: integrated %v, error %v", integrated, err)
	}
	found, integrated, err := FindIntegrated(context.Background(), f.dir, f.reviewed.Snapshot, "main", squash[:12])
	if err != nil || !integrated || found != squash {
		t.Fatalf("commit %s, integrated %v, error %v", found, integrated, err)
	}
	for name, at := range map[string]string{
		"not on the branch": f.reviewed.Snapshot,
		"unknown":           strings.Repeat("a", 40),
		"not a hash":        "main",
	} {
		if _, _, err := FindIntegrated(context.Background(), f.dir, f.reviewed.Snapshot, "main", at); !errors.Is(err, ErrNotOnBranch) {
			t.Errorf("%s: error %v", name, err)
		}
	}
	if _, _, err := FindIntegrated(context.Background(), f.dir, f.reviewed.Snapshot, "missing", ""); !errors.Is(err, ErrNotOnBranch) {
		t.Errorf("missing branch: error %v", err)
	}
}
