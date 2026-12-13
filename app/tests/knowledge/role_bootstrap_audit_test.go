package knowledge_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"

	knowledgemodel "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/model"
	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
)

type auditStore struct{ roles map[string]string }

func (s auditStore) Roles(context.Context) (map[string]string, error) { return s.roles, nil }
func (auditStore) GlobalKnowledge(context.Context, knowledgemodel.Kind) (map[string]string, error) {
	return nil, nil
}
func (auditStore) KnowledgeSource(context.Context) (knowledgemodel.Source, error) {
	return knowledgemodel.Source{}, nil
}

// TestBootstrapPayloadAudit captures the exact bootstrap the Context Builder
// would hand a native agent for each role and language, from a real knowledge
// checkout. It starts nothing and calls no inference API. It is an audit tool:
// it runs only when AE_AUDIT_KNOWLEDGE_ROOT names a checkout, and it writes the
// captured payload when AE_AUDIT_OUT names a directory.
func TestBootstrapPayloadAudit(t *testing.T) {
	root := os.Getenv("AE_AUDIT_KNOWLEDGE_ROOT")
	if root == "" {
		t.Skip("set AE_AUDIT_KNOWLEDGE_ROOT to audit a real knowledge checkout")
	}
	ctx := context.Background()
	_, roleDefs, err := knowledge.LoadRoles(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	roles := map[string]string{}
	for _, r := range roleDefs {
		roles[r.Name] = r.Instructions
	}
	builder := runtime.NewContextBuilder(auditStore{roles: roles}, knowledge.BuildKnowledgeContext)
	type row struct {
		Mode, Role, Languages      string
		RoleBytes, BootstrapBytes  int
		IndexBytes, EffectiveBytes int
		Loaded, Available          []string
		EffectiveTokensEstimate    int64
		EffectiveSHA256            string
	}
	var rows []row
	for _, manifestFirst := range []bool{false, true} {
		for _, role := range []string{"Developer", "Reviewer"} {
			for _, languages := range [][]string{{"go"}, {"go", "typescript"}} {
				contextSource := runtimeapi.ExecutionContextSource{
					Profile: teamapi.Profile{
						ID:        "audit",
						Name:      "Audit",
						Role:      role,
						Harness:   "CLAUDE",
						Languages: languages,
					},
					Task:          "Fix a failing Go test and update the TypeScript client",
					Phase:         "implement",
					KnowledgeRoot: root,
					ManifestFirst: manifestFirst,
				}
				preview, err := builder.BuildExecutionContext(ctx, contextSource)
				if err != nil {
					t.Fatal(err)
				}
				if preview.Release != nil {
					if err := preview.Release(); err != nil {
						t.Fatal(err)
					}
				}
				mode := map[bool]string{false: "FULL_BOOTSTRAP", true: "MANIFEST_FIRST"}[manifestFirst]
				r := row{
					Mode:                    mode,
					Role:                    role,
					Languages:               languages[0],
					RoleBytes:               len(preview.RoleInstructions),
					BootstrapBytes:          len(preview.BootstrapContent),
					IndexBytes:              len(preview.KnowledgeIndex),
					EffectiveBytes:          len(preview.EffectiveInstructions),
					Loaded:                  preview.LoadedDocuments,
					Available:               preview.AvailableDocuments,
					EffectiveTokensEstimate: preview.EstimatedTokens,
					EffectiveSHA256:         preview.ContextDigest,
				}
				if len(languages) > 1 {
					r.Languages += "+" + languages[1]
				}
				sort.Strings(r.Loaded)
				sort.Strings(r.Available)
				rows = append(rows, r)
				t.Logf("%-14s %-9s %-14s role=%6d bootstrap=%6d index=%6d effective=%6d (~%d tokens) loaded=%d available=%d",
					mode, role, r.Languages, r.RoleBytes, r.BootstrapBytes, r.IndexBytes, r.EffectiveBytes, r.EffectiveTokensEstimate, len(r.Loaded), len(r.Available))
				if out := os.Getenv("AE_AUDIT_OUT"); out != "" {
					name := mode + "-" + role + "-" + r.Languages
					if err := os.MkdirAll(out, 0o700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(out, name+".effective-instructions.txt"), []byte(preview.EffectiveInstructions), 0o600); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
	if out := os.Getenv("AE_AUDIT_OUT"); out != "" {
		data, err := json.MarshalIndent(rows, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, "summary.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
