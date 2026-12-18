package cli

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type inspection struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Revision  string   `json:"revision"`
	State     string   `json:"state"`
	Source    string   `json:"source"`
	Matches   []string `json:"matches"`
	Truncated bool     `json:"truncated"`
}

func repoCommands() []command {
	var commands []command
	for _, op := range []string{"list", "describe", "status", "changes", "deps", "search", "symbol", "refs"} {
		args, usage := 1, " <project>"
		switch op {
		case "search", "symbol", "refs":
			args, usage = 3, " <project> <repository-id> <text>"
		case "list":
		default:
			args, usage = 2, " <project> <repository-id>"
		}
		commands = append(commands, inspectionCommand(op, args, "antra repo "+op+usage+" [--json]"))
	}
	return commands
}

func inspectionCommand(op string, count int, usage string) command {
	return command{
		name:    op,
		summary: "Read scoped repository " + op + " information",
		usage:   usage,
		args:    count,
		setup: func(*flag.FlagSet) action {
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				result, err := client.GetProject(ctx, args[0])
				if err != nil {
					return nil, nil, err
				}
				var rows []inspection
				query := ""
				if len(args) == 3 {
					query = strings.TrimSpace(args[2])
					if query == "" || len(query) > 160 || strings.ContainsAny(query, "\n\r\x00") {
						return nil, nil, failure(CodeUsage, "use a single search term of 1 to 160 bytes")
					}
				}
				for _, repo := range result.Project.Repositories {
					if len(args) > 1 && args[1] != strconv.FormatInt(repo.ID, 10) {
						continue
					}
					if err := ctx.Err(); err != nil {
						return nil, nil, err
					}
					rows = append(rows, inspectRepository(ctx, repo, op, query))
				}
				if len(args) > 1 && len(rows) == 0 {
					return nil, nil, failure(CodeNotFound, "repository outside this project's linked set")
				}
				return rows, func(w io.Writer) {
					for _, row := range rows {
						fmt.Fprintf(w, "%d %q %s %s (%s)\n", row.ID, row.Name, row.Revision, row.State, row.Source)
						for _, hit := range row.Matches {
							fmt.Fprintf(w, "  %q\n", hit)
						}
						if row.Truncated {
							fmt.Fprintln(w, "  More results omitted. Narrow the query.")
						}
					}
				}, nil
			}
		},
	}
}

func inspectRepository(ctx context.Context, repo RepositoryView, op, query string) inspection {
	row := inspection{
		ID:      repo.ID,
		Name:    repo.Name,
		State:   "unavailable",
		Source:  "linked checkout",
		Matches: []string{},
	}
	dir := repo.LocalPath
	if !filepath.IsAbs(dir) {
		return row
	}
	root, err := readGit(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil || filepath.Clean(strings.TrimSpace(root)) != filepath.Clean(dir) {
		return row
	}
	head, err := readGit(ctx, dir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return row
	}
	row.Revision = strings.TrimSpace(head)
	status, err := readGit(ctx, dir, "status", "--porcelain=v1", "--ignore-submodules=all", "--untracked-files=normal")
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
		content, err = readGit(ctx, dir, "ls-files", "--", "go.mod", "*/go.mod", "go.work", "package.json", "*/package.json", "Cargo.toml", "*/Cargo.toml", "pyproject.toml", "*/pyproject.toml", "Gemfile", "*/Gemfile", "*.proto", "Dockerfile", "*/Dockerfile")
	default:
		row.Source = "tracked text matches, file and line only"
		mode, term := "-F", query
		if op == "symbol" {
			row.Source = "heuristic declarations, file and line only"
			mode, term = "-E", "(func|type|class|interface|const|function|def|struct|enum)[[:space:]]+(\\([^)]*\\)[[:space:]]+)?"+regexp.QuoteMeta(query)+"([^[:alnum:]_]|$)"
		}
		content, err = readGit(ctx, dir, "grep", "--no-color", "--no-textconv", "-n", "-I", mode, "-e", term, "--", "*.go", "*.ts", "*.tsx", "*.js", "*.jsx", "*.rb", "*.rs", "*.py", "*.java", "*.kt", "*.proto", "*.sql", "*.md")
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
	after, err := readGit(ctx, dir, "rev-parse", "--verify", "HEAD")
	if err != nil || after != head {
		row.State, row.Matches = "stale", nil
	}
	return row
}

var hitLocation = regexp.MustCompile(`:[0-9]+:`)

func readGit(ctx context.Context, dir string, args ...string) (string, error) {
	command := append([]string{"--no-pager", "--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-C", dir}, args...)
	cmd := exec.CommandContext(ctx, "git", command...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_NO_LAZY_FETCH=1", "LC_ALL=C"}
	cmd.WaitDelay = time.Second
	out := &boundedOutput{}
	cmd.Stdout = out
	err := cmd.Run()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 1 && args[0] == "grep" && out.buf.Len() == 0 {
		return "", nil
	}
	return out.buf.String(), err
}

type boundedOutput struct {
	buf bytes.Buffer
}

func (b *boundedOutput) Write(data []byte) (int, error) {
	if b.buf.Len()+len(data) > 512<<10 {
		return 0, errors.New("repository output too large")
	}
	return b.buf.Write(data)
}
