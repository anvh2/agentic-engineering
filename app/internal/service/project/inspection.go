package project

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
)

type Inspection struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Revision  string   `json:"revision"`
	State     string   `json:"state"`
	Source    string   `json:"source"`
	Matches   []string `json:"matches"`
	Truncated bool     `json:"truncated"`
}

func InspectRepository(ctx context.Context, id int64, name, dir, op, query string) Inspection {
	row := Inspection{
		ID:      id,
		Name:    name,
		State:   "unavailable",
		Source:  "linked checkout",
		Matches: []string{},
	}
	if !filepath.IsAbs(dir) {
		return row
	}
	root, err := workspace.InspectGit(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil || filepath.Clean(strings.TrimSpace(root)) != filepath.Clean(dir) {
		return row
	}
	head, err := workspace.InspectGit(ctx, dir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return row
	}
	row.Revision = strings.TrimSpace(head)
	status, err := workspace.InspectGit(ctx, dir, "status", "--porcelain=v1", "--ignore-submodules=all", "--untracked-files=normal")
	if err != nil {
		return row
	}
	row.State = "clean"
	if status != "" {
		row.State = "dirty"
	}
	var content string
	switch op {
	case "list":
		return row
	case "changes", "status":
		content = status
	case "map", "describe", "deps":
		row.Source = "tracked manifests"
		content, err = workspace.InspectGit(ctx, dir, "ls-files", "--", "go.mod", "*/go.mod", "go.work", "package.json", "*/package.json", "Cargo.toml", "*/Cargo.toml", "pyproject.toml", "*/pyproject.toml", "Gemfile", "*/Gemfile", "*.proto", "Dockerfile", "*/Dockerfile")
	default:
		row.Source = "tracked text matches, file and line only"
		mode, term := "-F", query
		if op == "symbol" {
			row.Source = "heuristic declarations, file and line only"
			mode, term = "-E", "(func|type|class|interface|const|function|def|struct|enum)[[:space:]]+(\\([^)]*\\)[[:space:]]+)?"+regexp.QuoteMeta(query)+"([^[:alnum:]_]|$)"
		}
		content, err = workspace.InspectGit(ctx, dir, "grep", "--no-color", "--no-textconv", "-n", "-I", mode, "-e", term, "--", "*.go", "*.ts", "*.tsx", "*.js", "*.jsx", "*.rb", "*.rs", "*.py", "*.java", "*.kt", "*.proto", "*.sql", "*.md")
	}
	if err != nil {
		row.State = "incomplete"
		row.Truncated = true
		return row
	}
	for line := range strings.SplitSeq(content, "\n") {
		if line == "" {
			continue
		}
		if len(row.Matches) == 40 {
			row.Truncated = true
			break
		}
		if op == "symbol" || op == "search" || op == "refs" {
			end := hitLocation.FindStringIndex(line)
			if end == nil {
				continue
			}
			line = line[:end[1]-1]
		}
		row.Matches = append(row.Matches, line[:min(len(line), 300)])
	}
	after, err := workspace.InspectGit(ctx, dir, "rev-parse", "--verify", "HEAD")
	if err != nil || after != head {
		row.State, row.Matches = "stale", nil
	}
	return row
}

var hitLocation = regexp.MustCompile(`:[0-9]+:`)
