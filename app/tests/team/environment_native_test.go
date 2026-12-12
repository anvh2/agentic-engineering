//go:build !agentmock

package team_test

import (
	"path/filepath"

	"context"
	"os"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/service/team/doctor"
	doctorapi "github.com/anvh2/agentic-engineering/app/internal/service/team/doctor/api"
)

func TestEnvironmentRunsGitInANativeBuild(t *testing.T) {
	marker := fakeGit(t)
	if got := checkState(t, doctor.Environment(context.Background(), "", ""), "Git execution"); got != "Passed" {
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
	if got := checkState(t, doctor.Environment(ctx, "", ""), "Git execution"); got != "Failed" {
		t.Fatalf("Git execution with a cancelled context = %q, want Failed", got)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("git ran despite a cancelled context: %v", err)
	}
}

// fakeGit puts a git on PATH that records that it ran.
func fakeGit(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	marker := filepath.Join(t.TempDir(), "ran")
	script := "#!/bin/sh\necho ran >> '" + marker + "'\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	return marker
}

func checkState(t *testing.T, checks []doctorapi.Check, name string) string {
	t.Helper()
	for _, check := range checks {
		if check.Name == name {
			return check.State
		}
	}
	t.Fatalf("no %q check in %+v", name, checks)
	return ""
}
