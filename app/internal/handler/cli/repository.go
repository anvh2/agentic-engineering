package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/service/project"
)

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
				var rows []project.Inspection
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

func inspectRepository(ctx context.Context, repo RepositoryView, op, query string) project.Inspection {
	return project.InspectRepository(ctx, repo.ID, repo.Name, repo.LocalPath, op, query)
}
