package document

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestTemplatesStartFromTheDefaultsAndReadTheTemplatesDirectory(t *testing.T) {
	dir := t.TempDir()
	service := &service{cfg: Config{TemplateDir: filepath.Join(dir, "missing")}, log: logr.Discard()}
	defaults := service.Templates()
	if len(defaults) != len(models.DocumentTypes) || defaults[0].Type != models.DocumentTypePlan || defaults[0].Custom {
		t.Fatalf("defaults = %+v", defaults)
	}
	for _, section := range []string{"## Objective", "## Background & Current Context", "## Proposed Approach", "## Technical Design", "## Constraints",
		"## Risks & Trade-offs", "## Acceptance Criteria", "## Out of Scope", "## References"} {
		if !strings.Contains(defaults[0].Content, section) {
			t.Fatalf("the Plan template has no %q", section)
		}
	}
	for name, body := range map[string]string{"plan.md": "# Our plan\n", "incident-review.md": "# Incident\n", "notes.txt": "ignored", ".hidden.md": "ignored"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	service.cfg.TemplateDir = dir
	templates := service.Templates()
	if len(templates) != len(models.DocumentTypes)+1 {
		t.Fatalf("templates = %+v", templates)
	}
	if templates[0].Content != "# Our plan\n" || !templates[0].Custom {
		t.Fatalf("plan.md did not replace the Plan template: %+v", templates[0])
	}
	extra := templates[len(templates)-1]
	if extra.Name != "incident-review" || extra.Type != models.DocumentTypeGeneral || !extra.Custom {
		t.Fatalf("extra template = %+v", extra)
	}
}
