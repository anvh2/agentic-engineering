package registry

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Fixture", "-c", "user.email=test@localhost", "-c", "core.hooksPath=/dev/null"}, args...)...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

func TestPublishedIsTheReleaseTagOnTheUpstreamRemote(t *testing.T) {
	remote := filepath.Join(t.TempDir(), "remote.git")
	if output, err := exec.Command("git", "init", "--quiet", "--bare", remote).CombinedOutput(); err != nil {
		t.Fatalf("init remote: %v: %s", err, output)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "--quiet", "-b", "main")
	git(t, dir, "commit", "--quiet", "--allow-empty", "-m", "release")
	git(t, dir, "remote", "add", "origin", remote)
	git(t, dir, "tag", "v1.2.3")
	registry := GoModules{}
	ctx := context.Background()
	if published, err := registry.Published(ctx, dir, "example.com/lib", "v1.2.3"); err != nil || published {
		t.Fatalf("a tag that was not pushed is not published: %v, %v", published, err)
	}
	git(t, dir, "push", "--quiet", "origin", "main", "v1.2.3")
	if published, err := registry.Published(ctx, dir, "example.com/lib", "v1.2.3"); err != nil || !published {
		t.Fatalf("Published() = %v, %v; want true once the tag is on the remote", published, err)
	}
	if published, err := registry.Published(ctx, dir, "example.com/lib", "v9.9.9"); err != nil || published {
		t.Fatalf("Published(v9.9.9) = %v, %v", published, err)
	}
	if _, err := registry.Published(ctx, t.TempDir(), "example.com/lib", "v1.2.3"); err == nil {
		t.Fatal("a directory that is not a repository answered a publication question")
	}
}

// fakeGo puts a `go` executable that behaves as a script first on PATH.
func fakeGo(t *testing.T, script string) {
	t.Helper()
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "go"), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", directory+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestAvailableReadsTheToolchainAnswer(t *testing.T) {
	tests := []struct {
		name      string
		script    string
		available bool
		failed    bool
	}{
		{name: "resolvable", script: `echo '{"Path":"example.com/lib","Version":"v1.2.3"}'`, available: true},
		{name: "resolves another version", script: `echo '{"Path":"example.com/lib","Version":"v1.2.4"}'`},
		{name: "unknown version", script: `echo "go: example.com/lib@v1.2.3: reading example.com/lib/@v/v1.2.3.info: 404 Not Found" >&2; exit 1`},
		{name: "network failure is not an answer", script: `echo "go: dial tcp: lookup proxy: no such host" >&2; exit 1`, failed: true},
		{name: "garbage output", script: `echo "not json"`, failed: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fakeGo(t, test.script)
			available, err := GoModules{}.Available(context.Background(), t.TempDir(), "example.com/lib", "v1.2.3")
			if (err != nil) != test.failed || available != test.available {
				t.Fatalf("Available() = %v, %v; want %v, failed %v", available, err, test.available, test.failed)
			}
		})
	}
}

func TestAvailablePassesNoOptionAndStaysReadOnly(t *testing.T) {
	record := filepath.Join(t.TempDir(), "args")
	fakeGo(t, `echo "$@" > `+record+`; echo '{"Version":"v1.2.3"}'`)
	if _, err := (GoModules{}).Available(context.Background(), t.TempDir(), "example.com/lib", "v1.2.3"); err != nil {
		t.Fatal(err)
	}
	args, err := os.ReadFile(record)
	if err != nil || strings.TrimSpace(string(args)) != "list -m -json example.com/lib@v1.2.3" {
		t.Fatalf("arguments = %q, %v", args, err)
	}
}
