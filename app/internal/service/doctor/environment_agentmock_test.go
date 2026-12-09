//go:build agentmock

package doctor

import (
	"context"
	"os"
	"testing"
)

func TestEnvironmentNeverRunsGitInAnAgentMockBuild(t *testing.T) {
	marker := fakeGit(t)
	if got := checkNamed(t, Environment(context.Background(), "", ""), "Git execution").State; got != "Not checked" {
		t.Fatalf("Git execution = %q, want Not checked", got)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("an agentmock build ran git: %v", err)
	}
}
