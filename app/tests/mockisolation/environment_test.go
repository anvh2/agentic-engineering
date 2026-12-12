//go:build agentmock

package mockisolation

import (
	"path/filepath"

	"context"
	"os"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/service/team/doctor"
	doctorapi "github.com/anvh2/agentic-engineering/app/internal/service/team/doctor/api"
)

func TestEnvironmentNeverRunsGitInAnAgentMockBuild(t *testing.T) {
	marker := fakeGit(t)
	if got := checkState(t, doctor.Environment(context.Background(), "", ""), "Git execution"); got != "Not checked" {
		t.Fatalf("Git execution = %q, want Not checked", got)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("an agentmock build ran git: %v", err)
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
