package runtime

import (
	"fmt"
	"sort"
	"strings"

	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
)

// effectiveInstructions composes the full configuration instructions string in a
// deterministic order without duplicate sections or issue-specific prompt data.
func effectiveInstructions(p runtimeapi.ExecutionContextPreview) string {
	var b strings.Builder
	if p.RoleInstructions != "" {
		fmt.Fprintf(&b, "# Role: %s\n%s\n\n", p.Role, strings.TrimSpace(p.RoleInstructions))
	}
	if p.BootstrapContent != "" {
		fmt.Fprintf(&b, "# Engineering Knowledge %s (pack status: %s, revision: %s)\nDocuments marked draft are provisional; approved rules are binding.\n%s\n",
			p.KnowledgeVersion, p.KnowledgeStatus, p.KnowledgeRevision, strings.TrimSpace(p.BootstrapContent))
	}
	if p.KnowledgeIndex != "" {
		fmt.Fprintf(&b, "\n# On-demand knowledge index (read a document only when relevant)\n%s\n", strings.TrimSpace(p.KnowledgeIndex))
	}
	if len(p.GlobalDocuments) > 0 {
		names := make([]string, 0, len(p.GlobalDocuments))
		for name := range p.GlobalDocuments {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			fmt.Fprintf(&b, "\n# Global: %s\n%s\n", name, strings.TrimSpace(p.GlobalDocuments[name]))
		}
	}
	if p.ProjectID != "" {
		var proj strings.Builder
		if p.ProjectProfile != nil {
			pr := p.ProjectProfile
			if pr.Application != "" {
				fmt.Fprintf(&proj, "- Application: %s\n", pr.Application)
			}
			if pr.Architecture != "" {
				fmt.Fprintf(&proj, "- Architecture: %s\n", pr.Architecture)
			}
			if pr.Languages != "" {
				fmt.Fprintf(&proj, "- Languages: %s\n", pr.Languages)
			}
			if pr.Frameworks != "" {
				fmt.Fprintf(&proj, "- Frameworks: %s\n", pr.Frameworks)
			}
			if pr.Storage != "" {
				fmt.Fprintf(&proj, "- Storage: %s\n", pr.Storage)
			}
			if pr.Capabilities != "" {
				fmt.Fprintf(&proj, "- Capabilities: %s\n", pr.Capabilities)
			}
			if pr.Exclude != "" {
				fmt.Fprintf(&proj, "- Exclude: %s\n", pr.Exclude)
			}
			if pr.Instructions != "" {
				fmt.Fprintf(&proj, "\n%s\n", strings.TrimSpace(pr.Instructions))
			}
		}
		if len(p.ProjectTools) > 0 {
			toolNames := make([]string, 0, len(p.ProjectTools))
			for name, tool := range p.ProjectTools {
				if tool.Enabled {
					toolNames = append(toolNames, name)
				}
			}
			sort.Strings(toolNames)
			for _, name := range toolNames {
				tool := p.ProjectTools[name]
				if tool.Notes != "" {
					fmt.Fprintf(&proj, "- Tool %s: %s\n", name, tool.Notes)
				} else {
					fmt.Fprintf(&proj, "- Tool %s: enabled\n", name)
				}
			}
		}
		if len(p.ProjectEnvironments) > 0 {
			for _, env := range p.ProjectEnvironments {
				fmt.Fprintf(&proj, "- Environment %s (%s): target=%s tools=%s\n", env.Name, env.Access, env.Target, env.Tools)
			}
		}
		if len(p.ProjectKnowledge) > 0 {
			kNames := make([]string, 0, len(p.ProjectKnowledge))
			for name := range p.ProjectKnowledge {
				kNames = append(kNames, name)
			}
			sort.Strings(kNames)
			for _, name := range kNames {
				fmt.Fprintf(&proj, "\n## Project Knowledge: %s\n%s\n", name, strings.TrimSpace(p.ProjectKnowledge[name]))
			}
		}
		if proj.Len() > 0 {
			fmt.Fprintf(&b, "\n# Project Configuration: %s (runtime safety rules and permissions remain enforced)\n%s",
				p.ProjectName, proj.String())
		}
	}
	return strings.TrimSpace(b.String())
}
