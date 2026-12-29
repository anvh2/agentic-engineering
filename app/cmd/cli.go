package cmd

import (
	"context"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/handler/cli"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
)

// isCLI reports whether the process was started as the Antra CLI: through
// the antra link, or with a CLI command as its first argument.
func isCLI(args []string) bool {
	if len(args) == 0 {
		return false
	}
	name := strings.TrimSuffix(filepath.Base(args[0]), ".exe")
	// --help prints the CLI usage instead of opening the desktop app.
	return name == cli.BinaryName || len(args) > 1 && (slices.Contains(cli.Commands, args[1]) || slices.Contains([]string{"help", "--help", "-h"}, args[1]))
}

// runCLI runs one CLI command without opening the store or starting Wails.
func runCLI(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return cli.Main(ctx, args, cli.IO{Stdout: os.Stdout, Stderr: os.Stderr, Getenv: os.Getenv})
}

// startCLI serves the agent CLI once the issue runtime is published, so every
// request it receives can be answered. It is called once, by start, after mu
// is released; the shim and socket work happens outside the lock and a failure
// leaves the desktop running without the CLI.
func (a *application) startCLI() {
	if a.grants == nil {
		return
	}
	a.mu.RLock()
	skip := a.stopped || a.issues == nil || a.cliServer != nil
	a.mu.RUnlock()
	if skip {
		return
	}
	dir, err := cli.InstallShim(a.cfg.DataDir)
	if err != nil {
		a.log.Error(err, "install the antra command link")
		dir = ""
	}
	server, err := cli.Listen(cli.SocketPath(a.cfg.DataDir), a.grants, a.cliSources(), a.log)
	if err != nil {
		a.log.Error(err, "start the Antra CLI server")
		return
	}
	a.mu.Lock()
	if a.stopped {
		a.mu.Unlock()
		a.closeCLI(context.Background(), server)
		return
	}
	a.cliServer = server
	a.cliBin = dir
	a.mu.Unlock()
}

func (a *application) stopCLI(ctx context.Context) {
	if a.grants != nil {
		a.grants.RevokeAll()
	}
	a.mu.Lock()
	server := a.cliServer
	a.cliServer = nil
	a.mu.Unlock()
	if server != nil {
		a.closeCLI(ctx, server)
	}
}

func (a *application) closeCLI(ctx context.Context, server *cli.Server) {
	shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), a.cfg.ShutdownTimeout)
	defer cancel()
	if err := server.Close(shutdown); err != nil {
		a.log.Error(err, "stop the Antra CLI server")
	}
}

// CLIGrants issues the credentials native agent sessions use to run antra.
func (a *application) CLIGrants() *cli.Grants { return a.grants }

// CLIBinDir is the directory to prepend to an agent session's PATH.
func (a *application) CLIBinDir() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.cliBin != "" {
		return a.cliBin
	}
	return cli.BinDir(a.cfg.DataDir)
}

// cliReady reports whether the CLI server is serving, so agents are only told
// about antra when it can answer.
func (a *application) cliReady() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.grants != nil && a.cliServer != nil
}

// agentAccess issues CLI credentials for one native agent session. The agent
// identity comes from the runtime, never from command arguments; the grant is
// revoked when the adapter process that received it shuts down.
func (a *application) agentAccess(agentID, projectID, conversationID int64, label string) (map[string]string, func()) {
	if !a.cliReady() || agentID <= 0 {
		return nil, func() {}
	}
	credentials, revoke := a.grants.Issue(cli.Scope{AgentID: agentID, ProjectID: projectID, ConversationID: conversationID, Label: label}, 0)
	env := credentials.Env()
	env["PATH"] = a.CLIBinDir()
	return env, revoke
}

// chatMemory is how a chat session whose sandbox blocks the CLI reads the
// Project Memory; false until the runtime has started.
func (a *application) chatMemory() (chat.MemoryAccess, bool) {
	started, err := a.current()
	if err != nil {
		return chat.MemoryAccess{}, false
	}
	return chat.MemoryAccess{URL: started.collaboration.endpoint.URL, Chats: started.collaboration.chats}, true
}

func (a *application) cliSources() cli.Sources {
	return cli.Sources{
		Records: func() (cli.Records, error) {
			records, err := a.readyRecords()
			if err != nil {
				return nil, err
			}
			return records, nil
		},
		Work: func() (cli.Work, error) {
			work, err := a.readyWork()
			if err != nil {
				return nil, err
			}
			return work, nil
		},
		Comments: func() (cli.Comments, error) {
			issues, err := a.readyIssues()
			if err != nil {
				return nil, err
			}
			return issues, nil
		},
		Executions: func() (cli.Executions, error) {
			started, err := a.current()
			if err != nil {
				return nil, err
			}
			return started.service, nil
		},
		Conversations: func() (cli.Conversations, error) {
			conversations, err := a.readyConversations()
			if err != nil {
				return nil, err
			}
			return conversations, nil
		},
		Documents: func() (cli.Documents, error) {
			started, err := a.current()
			if err != nil {
				return nil, err
			}
			return started.documents, nil
		},
		Memory: func() (cli.Memory, error) {
			started, err := a.current()
			if err != nil {
				return nil, err
			}
			return started.memory, nil
		},
		Objectives: func() (cli.Objectives, error) {
			started, err := a.current()
			if err != nil {
				return nil, err
			}
			return started.objectives, nil
		},
		CI: func() (cli.CI, error) { return ciReader(), nil },
		Confirm: func(ctx context.Context, scope cli.Scope, title, message string) (collaborationapi.Confirmation, error) {
			key := collaborationapi.ChatKey{AgentID: scope.AgentID, ProjectID: scope.ProjectID, ConversationID: scope.ConversationID}
			return a.chat.Confirm(ctx, key, title, message)
		},
		Notify: a.notifyIssue,
	}
}

// githubCI reads a pull request's checks with gh and names the GitHub
// repository of a checkout by its git remote.
type githubCI struct {
	github *remote.GitHub
}

func (c githubCI) Remote(ctx context.Context, dir string) (remote.Repository, error) {
	branch, err := workspace.TargetBranch(ctx, dir)
	if err != nil {
		branch = "main"
	}
	origin, err := workspace.ResolveRemote(ctx, dir, branch)
	if err != nil {
		return remote.Repository{}, err
	}
	return remote.ParseRepository(origin.URL)
}

func (c githubCI) Checks(ctx context.Context, repository remote.Repository, number int) (remote.PullRequestChecks, error) {
	return c.github.Checks(ctx, repository, number)
}

// notifyIssue tells the desktop that an issue changed, as the runtime does.
func (a *application) notifyIssue(issueID int64) {
	a.mu.RLock()
	runtime := a.issues
	a.mu.RUnlock()
	if runtime != nil && runtime.notify != nil {
		runtime.notify(issueID)
	}
}
