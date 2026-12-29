package qa_test

import (
	"context"
	"testing"
	"time"

	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/environment"
)

// Regression: the constraints preflight does understand keep their meaning.
func TestNodeConstraintsPreflightUnderstands(t *testing.T) {
	tools := toolDir(t, map[string]string{"node": `echo v22.14.0`, "npm": `exit 0`})
	cases := []struct {
		engine string
		ok     bool
	}{
		{">=18", true}, {"^22", true}, {"22.x", true}, {"^18 || ^20 || >=22", true}, {">=18 <23", true},
		{">=23", false}, {"^20", false}, {"<22", false},
	}
	for _, c := range cases {
		repo := t.TempDir()
		writeTree(t, repo, map[string]string{"package.json": `{"engines":{"node":"` + c.engine + `"}}`})
		err := environment.Check(context.Background(), repo, tools, 5*time.Second)
		if (err == nil) != c.ok {
			t.Errorf("engines %q: err = %v, want ok=%v", c.engine, err, c.ok)
		}
		if err != nil && exemodels.AsPreflightError(err) == nil {
			t.Errorf("engines %q: %v is not a structured preflight error", c.engine, err)
		}
	}
}

// Regression: a missing Go toolchain is reported with an actionable remedy.
func TestMissingGoToolchainIsActionable(t *testing.T) {
	repo := t.TempDir()
	writeTree(t, repo, map[string]string{"go.mod": "module example.com/api\n\ngo 1.22\n"})
	err := environment.Check(context.Background(), repo, t.TempDir(), 5*time.Second)
	failure := exemodels.AsPreflightError(err)
	if failure == nil {
		t.Fatalf("Check = %v, want a preflight error", err)
	}
	if failure.Code != exemodels.CodeToolMissing || failure.Remediation == "" {
		t.Fatalf("failure = %+v", failure)
	}
}
