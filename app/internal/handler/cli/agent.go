package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"text/tabwriter"

	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// AgentView is the CLI representation of a team agent.
type AgentView struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Role     string `json:"role"`
	Status   string `json:"status"`
	Harness  string `json:"harness"`
}

// AgentListResult is the response of agent list.
type AgentListResult struct {
	Agents []AgentView `json:"agents"`
}

// AgentResult is the response of agent get.
type AgentResult struct {
	Agent AgentView `json:"agent"`
}

var agentCommands = []command{
	{
		name:    "list",
		summary: "List team agents",
		usage:   "antra agent list [--all] [--json]",
		setup: func(fs *flag.FlagSet) action {
			all := fs.Bool("all", false, "include inactive agents")
			return func(ctx context.Context, client *Client, _ []string) (any, func(io.Writer), error) {
				result, err := client.ListAgents(ctx, *all)
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printAgents(w, result.Agents) }, nil
			}
		},
	},
	{
		name:    "get",
		summary: "Show one team agent",
		usage:   "antra agent get <id|username> [--json]",
		args:    1,
		setup: func(*flag.FlagSet) action {
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				result, err := client.GetAgent(ctx, args[0])
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printAgents(w, []AgentView{result.Agent}) }, nil
			}
		},
	},
}

// ListAgents lists active agents, or every agent when all is set.
func (c *Client) ListAgents(ctx context.Context, all bool) (AgentListResult, error) {
	query := url.Values{}
	if all {
		query.Set("all", "true")
	}
	var result AgentListResult
	err := c.do(ctx, http.MethodGet, "/v1/agents", query, nil, &result)
	return result, err
}

// GetAgent reads one agent by numeric id or username.
func (c *Client) GetAgent(ctx context.Context, ref string) (AgentResult, error) {
	var result AgentResult
	err := c.do(ctx, http.MethodGet, "/v1/agents/"+url.PathEscape(strings.TrimSpace(strings.TrimPrefix(ref, "@"))), nil, nil, &result)
	return result, err
}

func (s *Server) listAgents(ctx context.Context, c *call) (any, *Error) {
	records, failed := s.records()
	if failed != nil {
		return nil, failed
	}
	agents, failed := allAgents(ctx, records)
	if failed != nil {
		return nil, failed
	}
	all := c.request.URL.Query().Get("all") == "true"
	result := AgentListResult{Agents: []AgentView{}}
	for _, agent := range agents {
		if all || agent.Status == models.AgentStatusActive {
			result.Agents = append(result.Agents, agentView(agent))
		}
	}
	return result, nil
}

func (s *Server) getAgent(ctx context.Context, c *call) (any, *Error) {
	records, failed := s.records()
	if failed != nil {
		return nil, failed
	}
	agents, failed := allAgents(ctx, records)
	if failed != nil {
		return nil, failed
	}
	ref := strings.TrimSpace(c.request.PathValue("ref"))
	id, numeric := strconv.ParseInt(ref, 10, 64)
	for _, agent := range agents {
		if numeric == nil && agent.ID == id || numeric != nil && strings.EqualFold(agent.Username, ref) {
			return AgentResult{Agent: agentView(agent)}, nil
		}
	}
	return nil, failure(CodeNotFound, fmt.Sprintf("agent %s was not found", ref))
}

func agentView(agent teamapi.Agent) AgentView {
	return AgentView{ID: agent.ID, Username: agent.Username, Name: agent.Name, Role: agent.Role.Name, Status: string(agent.Status), Harness: string(agent.Harness)}
}

func printAgents(w io.Writer, agents []AgentView) {
	if len(agents) == 0 {
		fmt.Fprintln(w, "No agents.")
		return
	}
	table := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "ID\tUSERNAME\tNAME\tROLE\tHARNESS\tSTATUS")
	for _, agent := range agents {
		fmt.Fprintf(table, "%d\t%s\t%s\t%s\t%s\t%s\n", agent.ID, agent.Username, oneLine(agent.Name), agent.Role, agent.Harness, agent.Status)
	}
	_ = table.Flush()
}
