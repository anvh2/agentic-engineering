//go:build !agentmock

package doctor

import (
	"context"
	"os"
	"testing"
)

func TestEnvironmentRunsGitInANativeBuild(t *testing.T) {
	marker := fakeGit(t)
	if got := checkNamed(t, Environment(context.Background(), "", ""), "Git execution").State; got != "Passed" {
		t.Fatalf("Git execution = %q, want Passed", got)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("git did not run: %v", err)
	}
}

func TestEnvironmentGitProbeHonoursCancellation(t *testing.T) {
	marker := fakeGit(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := checkNamed(t, Environment(ctx, "", ""), "Git execution").State; got != "Failed" {
		t.Fatalf("Git execution with a cancelled context = %q, want Failed", got)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("git ran despite a cancelled context: %v", err)
	}
}
