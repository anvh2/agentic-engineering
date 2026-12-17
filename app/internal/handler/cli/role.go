package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// RoleView is the CLI representation of a team role. Role instructions are
// part of the role's definition and are returned only by role get.
type RoleView struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Status       string `json:"status"`
	Instructions string `json:"instructions,omitempty"`
}

// RoleListResult is the response of role list.
type RoleListResult struct {
	Roles []RoleView `json:"roles"`
}

// RoleResult is the response of role get.
type RoleResult struct {
	Role RoleView `json:"role"`
}

var roleCommands = []command{
	{
		name:    "list",
		summary: "List team roles",
		usage:   "antra role list [--all] [--json]",
		setup: func(fs *flag.FlagSet) action {
			all := fs.Bool("all", false, "include inactive roles")
			return func(ctx context.Context, client *Client, _ []string) (any, func(io.Writer), error) {
				result, err := client.ListRoles(ctx, *all)
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printRoles(w, result.Roles) }, nil
			}
		},
	},
	{
		name:    "get",
		summary: "Show one team role with its instructions",
		usage:   "antra role get <id|name> [--json]",
		args:    1,
		setup: func(*flag.FlagSet) action {
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				result, err := client.GetRole(ctx, args[0])
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) {
					printRoles(w, []RoleView{result.Role})
					if result.Role.Instructions != "" {
						fmt.Fprintf(w, "\n%s\n", result.Role.Instructions)
					}
				}, nil
			}
		},
	},
}

// ListRoles lists active roles, or every role when all is set.
func (c *Client) ListRoles(ctx context.Context, all bool) (RoleListResult, error) {
	query := url.Values{}
	if all {
		query.Set("all", "true")
	}
	var result RoleListResult
	err := c.do(ctx, http.MethodGet, "/v1/roles", query, nil, &result)
	return result, err
}

// GetRole reads one role by numeric id or name.
func (c *Client) GetRole(ctx context.Context, ref string) (RoleResult, error) {
	var result RoleResult
	err := c.do(ctx, http.MethodGet, "/v1/roles/"+url.PathEscape(strings.TrimSpace(ref)), nil, nil, &result)
	return result, err
}

func (s *Server) listRoles(ctx context.Context, c *call) (any, *Error) {
	roles, failed := s.allRoles(ctx)
	if failed != nil {
		return nil, failed
	}
	all := c.request.URL.Query().Get("all") == "true"
	result := RoleListResult{Roles: []RoleView{}}
	for _, role := range roles {
		if all || role.Status == models.RoleStatusActive {
			result.Roles = append(result.Roles, RoleView{ID: role.ID, Name: role.Name, Status: string(role.Status)})
		}
	}
	return result, nil
}

func (s *Server) getRole(ctx context.Context, c *call) (any, *Error) {
	roles, failed := s.allRoles(ctx)
	if failed != nil {
		return nil, failed
	}
	ref := strings.TrimSpace(c.request.PathValue("ref"))
	id, numeric := strconv.ParseInt(ref, 10, 64)
	for _, role := range roles {
		if numeric == nil && role.ID == id || numeric != nil && strings.EqualFold(role.Name, ref) {
			return RoleResult{Role: RoleView{ID: role.ID, Name: role.Name, Status: string(role.Status), Instructions: role.Instructions}}, nil
		}
	}
	return nil, failure(CodeNotFound, fmt.Sprintf("role %s was not found", ref))
}

func (s *Server) allRoles(ctx context.Context) ([]models.Role, *Error) {
	records, failed := s.records()
	if failed != nil {
		return nil, failed
	}
	roles, err := records.Roles(ctx)
	if err != nil {
		return nil, serviceError(err)
	}
	sort.Slice(roles, func(i, j int) bool { return roles[i].ID < roles[j].ID })
	return roles, nil
}

func printRoles(w io.Writer, roles []RoleView) {
	if len(roles) == 0 {
		fmt.Fprintln(w, "No roles.")
		return
	}
	table := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "ID\tNAME\tSTATUS")
	for _, role := range roles {
		fmt.Fprintf(table, "%d\t%s\t%s\n", role.ID, oneLine(role.Name), role.Status)
	}
	_ = table.Flush()
}
