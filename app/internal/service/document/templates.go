package document

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	api "github.com/anvh2/agentic-engineering/app/api/document"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// maxTemplateBytes bounds a custom template file.
const maxTemplateBytes = 64 * 1024

// builtinTemplates are starting points only. Nothing parses or requires
// their sections.
var builtinTemplates = map[models.DocumentType]string{
	models.DocumentTypePlan: `# Title

## Objective

## Background & Current Context

## Proposed Approach

## Technical Design

## Constraints

## Risks & Trade-offs

## Acceptance Criteria

## Out of Scope

## References
`,
	models.DocumentTypeDesign: `# Title

## Context

## Goals and Non-goals

## Design

## Alternatives Considered

## Risks

## References
`,
	models.DocumentTypeDecision: `# Title

## Status

## Context

## Decision

## Consequences
`,
	models.DocumentTypeSpecification: `# Title

## Purpose

## Behavior

## Interfaces

## Errors and Edge Cases

## Acceptance Criteria
`,
	models.DocumentTypeGuideline: `# Title

## Scope

## Guidance

## Examples
`,
	models.DocumentTypeRetrospective: `# Title

## Summary

## What Went Well

## What Did Not

## Actions
`,
	models.DocumentTypeGeneral: `# Title
`,
	models.DocumentTypeReport: `# Title

## Verdict

READY, LIMITATIONS or NOT_READY, as recorded with the report, and why.

## Verified Commits

The commit of each repository this report verified.

## Evidence

The evidence records (EV-n) that support the verdict.

## Limitations and Risks

## Follow-ups
`,
}

// Templates returns the built-in template of every type, each replaced by a
// file named after the type (plan.md) in the templates directory, followed
// by the directory's other Markdown files as general templates. A new or
// changed file is read on the next call; no migration or restart is needed.
func (s *service) Templates() []api.Template {
	result := make([]api.Template, 0, len(models.DocumentTypes))
	for _, kind := range models.DocumentTypes {
		result = append(result, api.Template{Type: kind, Name: typeName(kind), Content: builtinTemplates[kind]})
	}
	if s.cfg.TemplateDir == "" {
		return result
	}
	entries, err := os.ReadDir(s.cfg.TemplateDir)
	if err != nil {
		if !os.IsNotExist(err) {
			s.log.Error(err, "read document templates", "dir", s.cfg.TemplateDir)
		}
		return result
	}
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), ".md")
		if !ok || entry.IsDir() || strings.HasPrefix(name, ".") {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxTemplateBytes {
			continue
		}
		content, err := os.ReadFile(filepath.Join(s.cfg.TemplateDir, entry.Name()))
		if err != nil {
			continue
		}
		kind := models.DocumentType(strings.ToUpper(name))
		if at := slices.IndexFunc(result, func(t api.Template) bool { return !t.Custom && t.Type == kind }); at >= 0 {
			result[at].Content, result[at].Custom = string(content), true
			continue
		}
		result = append(result, api.Template{Type: models.DocumentTypeGeneral, Name: name, Content: string(content), Custom: true})
	}
	return result
}

func typeName(kind models.DocumentType) string {
	lower := strings.ToLower(string(kind))
	return strings.ToUpper(lower[:1]) + lower[1:]
}
