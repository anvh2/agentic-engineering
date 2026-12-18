//go:build qarepro

package qa_test

import (
	"context"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/handler/desktop"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// QA-017: linking a folder that is not a Git repository asks to initialize
// Git and then to "Record the N files in a first commit". The confirmation
// gives only a count, and the first commit records everything Git does not
// ignore. In a folder with no .gitignore that includes .env files and
// private keys, which are then in every issue worktree and in any branch or
// patch Antra delivers. The confirmation must name such files, or the first
// commit must leave them out.
func TestQA017FirstCommitDoesNotSilentlyRecordSecrets(t *testing.T) {
	home := t.TempDir()
	writeTree(t, home, map[string]string{".gitconfig": "[user]\n\tname = Owner\n\temail = owner@localhost\n"})
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		".env":       "STRIPE_SECRET=placeholder\n",
		"id_rsa":     "-----BEGIN OPENSSH PRIVATE KEY-----\nplaceholder\n",
		"src/app.js": "console.log('hi')\n",
	})

	session := &desktop.Session{}
	session.Set(context.Background())
	c := desktop.NewHarnessConsole(session, nil, desktop.FolderGit{Resolve: workspace.Resolve, Initialize: workspace.Initialize, CommitInitial: workspace.CommitInitial})
	created, err := c.InitializeRepository(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.CommitInitialFiles(created.Root); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("git", "-C", created.Root, "ls-tree", "-r", "--name-only", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	committed := strings.Fields(string(out))
	t.Logf("confirmation data: %+v; committed: %v", created, committed)
	for _, secret := range []string{".env", "id_rsa"} {
		for _, path := range committed {
			if path == secret {
				t.Errorf("%s was recorded in the first commit, and the confirmation (%d files) did not name it", secret, created.Files)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(created.Root, ".git")); err != nil {
		t.Fatal(err)
	}
}
