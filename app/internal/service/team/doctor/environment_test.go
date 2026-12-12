package doctor

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	doctorapi "github.com/anvh2/agentic-engineering/app/internal/service/team/doctor/api"
)

// fakeGit puts a git executable that records each run first on PATH and
// returns the file it writes to.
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

func checkNamed(t *testing.T, checks []doctorapi.Check, name string) doctorapi.Check {
	t.Helper()
	for _, check := range checks {
		if check.Name == name {
			return check
		}
	}
	t.Fatalf("no %q check in %+v", name, checks)
	return doctorapi.Check{}
}

func TestEnvironmentInspectsTheSuppliedLocations(t *testing.T) {
	fakeGit(t)
	data, cache := t.TempDir(), t.TempDir()
	checks := Environment(context.Background(), data, cache)
	for name, want := range map[string]string{
		"Application storage": "Detected",
		"Application cache":   "Detected",
		"Knowledge cache":     "Not created",
	} {
		if got := checkNamed(t, checks, name).State; got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	for _, name := range []string{"Application storage", "Application cache", "Knowledge cache"} {
		if got := checkNamed(t, Environment(context.Background(), "", ""), name).State; got != "Not checked" {
			t.Errorf("%s without a supplied location = %q, want Not checked", name, got)
		}
	}
}
