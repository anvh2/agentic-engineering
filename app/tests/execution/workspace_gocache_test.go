package execution_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// QA-015: every native session shares one Go build cache, so a new session
// does not compile from scratch, and the per-session caches of earlier builds
// are removed instead of piling up in the temporary directory.
func TestNativeSessionsShareOneGoBuildCache(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	legacy := filepath.Join(temp, "ae-native-cache", "42")
	if err := os.MkdirAll(filepath.Join(legacy, "00"), 0o700); err != nil {
		t.Fatal(err)
	}
	// A session's go.work folder unused for over a week goes; a recent one stays.
	stale, recent := filepath.Join(temp, "ae-native-cache", "sessions", "7"), filepath.Join(temp, "ae-native-cache", "sessions", "8")
	for _, dir := range []string{stale, recent} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)

	specs := append(f.AssigneeAdapter().Specs(), f.ReviewerAdapter().Specs()...)
	if len(specs) < 2 {
		t.Fatalf("turns = %d", len(specs))
	}
	want := filepath.Join(temp, "ae-native-cache")
	sessions := map[string]bool{}
	for _, spec := range specs {
		if spec.CacheDirectory != want {
			t.Fatalf("turn cache = %q; want the shared %q", spec.CacheDirectory, want)
		}
		sessions[spec.SessionID] = true
	}
	if len(sessions) < 2 {
		t.Fatalf("the turns ran in %d native session(s); the test needs two", len(sessions))
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("the per-session cache of an earlier build is still there: %v", err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("a session go.work folder unused for 8 days is still there: %v", err)
	}
	if _, err := os.Stat(recent); err != nil {
		t.Fatalf("a recent session go.work folder was removed: %v", err)
	}
}
