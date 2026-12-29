package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/buildinfo"
)

// DefaultTimeout bounds one CLI command unless --timeout says otherwise.
const DefaultTimeout = 15 * time.Second

// Commands are the top-level words that make the Antra binary act as the
// CLI instead of starting the desktop application.
var Commands = []string{"issue", "project", "agent", "role", "objective", "documents", "evidence", "owner", "knowledge", "repo", "guide", "version"}

// IO is the process environment of one CLI invocation.
type IO struct {
	Stdout, Stderr io.Writer
	Getenv         func(string) string
}

// action runs a parsed command. It returns the JSON result and a function
// that prints the same result for a human.
type action func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error)

type command struct {
	name, summary, usage string
	args                 int
	// timeout is the default of --timeout; zero means DefaultTimeout.
	timeout time.Duration
	setup   func(fs *flag.FlagSet) action
}

// group is a top-level noun such as "issue" with its commands.
type group struct {
	name, summary, note string
	commands            []command
}

var (
	issueCommands = []command{listCommand, getCommand, createCommand, updateCommand, assignCommand, commentCommand, messageCommand, startCommand, stopCommand, integrateCommand, executionCommand, conversationCommand}
	groups        = []group{
		{name: "issue", summary: "List, read, create, update, assign, comment on, start and stop issues", commands: issueCommands,
			note: "Issues are named by their numeric id or their key, such as AEP-12."},
		{name: "project", summary: "List and read projects (read-only)", commands: projectCommands,
			note: "Projects are named by their numeric id or their key, such as AEP."},
		{name: "agent", summary: "List and read team agents (read-only)", commands: agentCommands,
			note: "Agents are named by their numeric id or their username."},
		{name: "role", summary: "List and read team roles (read-only)", commands: roleCommands,
			note: "Roles are named by their numeric id or their name."},
		{name: "objective", summary: "List, read, create and steer objectives: the initiatives that own issues and documents", commands: objectiveCommands,
			note: "Objectives are named by their numeric id or their key, such as AEP-OBJ-1. The Owner approves an objective with its plan,\nand accepts it once every issue is reviewed and integrated; issues start only after the approval."},
		{name: "documents", summary: "Search, read and write the project's Markdown documents: plans, designs, decisions, reports", commands: documentCommands,
			note: "Documents are named by their numeric id or their key, such as AEP-PLAN-1. A revision, once stored, never changes;\na plan belongs to an objective, which the Owner approves in Antra.\nA report (--type report) names the plan it verifies, a verdict and the verified commits."},
		{name: "evidence", summary: "Record and read verification evidence of a plan: checks, screenshots, notes, CI", commands: evidenceCommands,
			note: "Evidence belongs to a plan (AEP-PLAN-3) and to one repository and commit; each record is EV-<n> and is never changed.\nAn agent records the checks it ran itself; Antra never runs them, and reads CI from GitHub on its own."},
		{name: "owner", summary: "Ask the Owner to approve actions only the Owner may take", commands: ownerCommands,
			note: "The command waits up to 10 minutes for the Owner's answer on a card in this conversation: give your shell tool its\nlongest timeout. An approval covers the listed actions once; a rejection or no answer changes nothing."},
	}
)

const rootUsage = `Antra CLI: the agent interface to the running Antra application.

Usage:
  antra <command> [arguments] [flags]

Commands:
  issue     List, read, create, update, assign, comment on, start and stop issues
  project   List and read projects (read-only)
  agent     List and read team agents (read-only)
  role      List and read team roles (read-only)
  objective List, read, create and steer objectives: the initiatives that own issues and documents
  documents Search, read and write the project's Markdown documents: plans, designs, decisions, reports
  evidence  Record and read verification evidence of a plan: checks, screenshots, notes, CI
  owner     Ask the Owner to approve closing issues and accepting objectives
  knowledge List and read the engineering knowledge for your role
  repo      Map a repository and navigate its code; try Grep, Read, rg and your LSP tool first
  guide     Read Antra's playbooks: lead-planning, lead-orchestration, lead-integration
  version   Print the Antra build

Issue, project, agent, role, objective, documents, evidence and owner commands talk to the running Antra desktop
application through ANTRA_CLI_SOCKET with the token in ANTRA_CLI_TOKEN.
Knowledge commands read ANTRA_KNOWLEDGE_DIR. Antra sets these for the agent
sessions it starts. Repo commands need neither the application nor a token.

Exit codes: 0 ok, 1 failure, 2 usage, 3 Antra not running or not ready,
4 unauthorized, 5 not found, 6 conflict.

Run "antra <command> --help" for the commands of a group.
`

// Main runs one CLI invocation and returns the process exit code.
func Main(ctx context.Context, args []string, env IO) int {
	if len(args) == 0 || isHelp(args[0]) {
		fmt.Fprint(env.Stdout, rootUsage)
		if len(args) == 0 {
			return ExitUsage
		}
		return ExitOK
	}
	if args[0] == "version" {
		return runVersion(args[1:], env)
	}
	if args[0] == "guide" {
		return runGuide(args[1:], env)
	}
	if args[0] == "knowledge" {
		return runKnowledge(args[1:], env)
	}
	if args[0] == "repo" {
		return runRepo(ctx, args[1:], env)
	}
	for _, g := range groups {
		if g.name == args[0] {
			return runGroup(ctx, g, args[1:], env)
		}
	}
	fmt.Fprintf(env.Stderr, "antra: unknown command %q\n\n%s", args[0], rootUsage)
	return ExitUsage
}

func isHelp(arg string) bool { return arg == "help" || arg == "--help" || arg == "-h" }

func (g group) usage() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Usage:\n  antra %s <command> [arguments] [flags]\n\nCommands:\n", g.name)
	w := tabwriter.NewWriter(&b, 0, 4, 2, ' ', 0)
	for _, cmd := range g.commands {
		fmt.Fprintf(w, "  %s\t%s\n", cmd.name, cmd.summary)
	}
	_ = w.Flush()
	fmt.Fprintf(&b, "\n%s\nRun \"antra %s <command> --help\" for the flags of a command.\n", g.note, g.name)
	return b.String()
}

func runGroup(ctx context.Context, g group, args []string, env IO) int {
	if len(args) == 0 || isHelp(args[0]) {
		fmt.Fprint(env.Stdout, g.usage())
		if len(args) == 0 {
			return ExitUsage
		}
		return ExitOK
	}
	for _, cmd := range g.commands {
		if cmd.name == args[0] {
			return run(ctx, g.name, cmd, args[1:], env)
		}
	}
	fmt.Fprintf(env.Stderr, "antra: unknown %s command %q\n\n%s", g.name, args[0], g.usage())
	return ExitUsage
}

func run(ctx context.Context, noun string, cmd command, args []string, env IO) int {
	fs := flag.NewFlagSet("antra "+noun+" "+cmd.name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	jsonOut := fs.Bool("json", false, "print the result, or the error, as JSON on stdout")
	limit := cmd.timeout
	if limit == 0 {
		limit = DefaultTimeout
	}
	timeout := fs.Duration("timeout", limit, "give up after this long")
	act := cmd.setup(fs)
	positional, err := parse(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintf(env.Stdout, "%s\n\nUsage:\n  %s\n\nFlags:\n", cmd.summary, cmd.usage)
		fs.SetOutput(env.Stdout)
		fs.PrintDefaults()
		return ExitOK
	}
	report := func(e *Error) int {
		if *jsonOut {
			writeResult(env.Stdout, errorEnvelope{Error: e})
		} else {
			fmt.Fprintf(env.Stderr, "antra: %s\n", e.Message)
		}
		return ExitCode(e.Code)
	}
	if err != nil {
		return report(failure(CodeUsage, err.Error()+"; usage: "+cmd.usage))
	}
	if len(positional) != cmd.args {
		return report(failure(CodeUsage, "usage: "+cmd.usage))
	}
	if *timeout <= 0 {
		return report(failure(CodeUsage, "--timeout must be positive"))
	}
	client := clientFrom(env)
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	result, human, err := act(ctx, client, positional)
	if err != nil {
		var public *Error
		if !errors.As(err, &public) {
			public = failure(CodeInternal, err.Error())
		}
		return report(public)
	}
	if *jsonOut {
		writeResult(env.Stdout, result)
	} else {
		human(env.Stdout)
	}
	return ExitOK
}

// parse accepts flags before and after positional arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return positional, nil
		}
		positional = append(positional, args[0])
		args = args[1:]
	}
}

// clientFrom returns the client for the session. A client without a socket
// or token fails its first request, so a command reports a mistake in its own
// arguments before it says that Antra cannot be reached.
func clientFrom(env IO) *Client {
	socket := strings.TrimSpace(env.Getenv(envSocket))
	if socket == "" {
		return &Client{unavailable: failure(CodeNotRunning, "Antra is not running for this session: "+envSocket+" is not set")}
	}
	token := strings.TrimSpace(env.Getenv(envToken))
	if token == "" {
		return &Client{unavailable: failure(CodeUnauthorized, envToken+" is not set")}
	}
	return NewClient(socket, token)
}

func writeResult(w io.Writer, v any) {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(v)
}

func runVersion(args []string, env IO) int {
	fs := flag.NewFlagSet("antra version", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	jsonOut := fs.Bool("json", false, "print the build as JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(env.Stdout, "Print the Antra build.\n\nUsage:\n  antra version [--json]\n")
			return ExitOK
		}
		fmt.Fprintf(env.Stderr, "antra: %s; usage: antra version [--json]\n", err)
		return ExitUsage
	}
	build := buildinfo.Current()
	if *jsonOut {
		writeResult(env.Stdout, build)
		return ExitOK
	}
	if build.Version != "" {
		fmt.Fprintf(env.Stdout, "antra %s %s (%s)\n", build.Version, build.Label(), build.GoVersion)
		return ExitOK
	}
	fmt.Fprintf(env.Stdout, "antra %s (%s)\n", build.Label(), build.GoVersion)
	return ExitOK
}
