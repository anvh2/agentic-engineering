package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/anvh2/agentic-engineering/app/internal/service/repository"
)

// envWorktrees lists the worktrees of an issue, as a path list. Antra sets it
// for an execution, so the map covers exactly those.
const envWorktrees = "ANTRA_WORKTREES"

const repoUsage = `Usage:
  antra repo map [--dir <path>]... [--depth <n>] [--max-bytes <n>] [--json]
  antra repo nav <operation> [arguments] [flags]

Use your harness's own tools first: Grep, Read, rg and its own LSP tool.
antra repo adds a short map of a repository and, where there is no LSP tool,
one-shot code navigation. Both work without the Antra application and without
credentials. Nothing is indexed and no process stays after a command.

Commands:
  map   Branch, commit, uncommitted files, modules, entry points and directories
  nav   Definition, references, implementations and symbols
`

const repoMapUsage = `Usage:
  antra repo map [--dir <path>]... [--depth <n>] [--max-bytes <n>] [--json]

Print one section per Git worktree: branch, commit, uncommitted files, modules,
entry points and directories with file counts. Ignored files, generated
directories and secret-like names are left out. Without --dir the map covers
the directories in ANTRA_WORKTREES, or else the current worktree. A --dir below
a worktree's root limits its section to that directory. The command gives up
after 10 s.

To find text, use your Grep tool or rg.

Flags:
`

const repoNavUsage = `Usage:
  antra repo nav definition <file:line:column> [--json]
  antra repo nav references <file:line:column> [--json]
  antra repo nav implementations <file:line:column> [--json]
  antra repo nav symbols <file> [--json]
  antra repo nav symbols --query <text> [--json]

Use your harness's own LSP tool first if it has one, and Grep or rg for text.
Run it in the worktree the file belongs to. Lines and columns count from 1;
columns count bytes. Go is supported, through gopls, which must be installed.
GOCACHE must be writable; a first run on an empty build cache can take 20 s or
more. At most 100 locations or 8 KiB are listed, locations outside the worktree
are counted only, and the command gives up after 60 s.
`

var navOperations = map[string]repository.Operation{
	"definition":      repository.Definition,
	"references":      repository.References,
	"implementations": repository.Implementations,
	"symbols":         repository.Symbols,
}

// dirList collects a repeated --dir.
type dirList []string

func (d *dirList) String() string { return strings.Join(*d, string(os.PathListSeparator)) }

func (d *dirList) Set(value string) error {
	if strings.TrimSpace(value) == "" {
		return errors.New("a directory must not be empty")
	}
	*d = append(*d, value)
	return nil
}

func runRepo(ctx context.Context, args []string, env IO) int {
	// git and the provider run in process groups of their own, so a hang-up of
	// the caller's shell reaches them only through this command.
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGHUP)
	defer stop()
	if len(args) == 0 || isHelp(args[0]) {
		fmt.Fprint(env.Stdout, repoUsage)
		if len(args) == 0 {
			return ExitUsage
		}
		return ExitOK
	}
	if args[0] == "map" {
		return runRepoMap(ctx, args[1:], env)
	}
	if args[0] == "nav" {
		return runRepoNav(ctx, args[1:], env)
	}
	fmt.Fprintf(env.Stderr, "antra: unknown repo command %q\n\n%s", args[0], repoUsage)
	return ExitUsage
}

func runRepoMap(ctx context.Context, args []string, env IO) int {
	fs := flag.NewFlagSet("antra repo map", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var dirs dirList
	fs.Var(&dirs, "dir", "a worktree, or a directory in one; repeat for several")
	depth := fs.Int("depth", repository.DefaultMapDepth, "how many directory levels to list")
	maxBytes := fs.Int("max-bytes", repository.DefaultMapBytes, "the output limit, at most 32768")
	jsonOut := fs.Bool("json", false, "print the result, or the error, as JSON on stdout")
	positional, err := parse(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(env.Stdout, repoMapUsage)
		fs.SetOutput(env.Stdout)
		fs.PrintDefaults()
		return ExitOK
	}
	if err != nil {
		return reportRepo(env, *jsonOut, failure(CodeUsage, err.Error()))
	}
	if len(positional) > 0 {
		return reportRepo(env, *jsonOut, failure(CodeUsage, "repo map takes no arguments; name a directory with --dir"))
	}
	if len(dirs) == 0 {
		dirs = slices.DeleteFunc(filepath.SplitList(env.Getenv(envWorktrees)), func(dir string) bool { return dir == "" })
	}
	if len(dirs) == 0 {
		dirs = dirList{"."}
	}
	request := repository.MapRequest{
		Dirs:     dirs,
		Depth:    *depth,
		MaxBytes: *maxBytes,
		JSON:     *jsonOut,
	}
	result, err := repository.ReadMap(ctx, request)
	if err != nil {
		return reportRepo(env, *jsonOut, repositoryError(err))
	}
	fmt.Fprint(env.Stdout, result.Encode(*jsonOut))
	return ExitOK
}

func runRepoNav(ctx context.Context, args []string, env IO) int {
	fs := flag.NewFlagSet("antra repo nav", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	query := fs.String("query", "", "search the module's symbols for this text")
	jsonOut := fs.Bool("json", false, "print the result, or the error, as JSON on stdout")
	positional, err := parse(fs, args)
	if errors.Is(err, flag.ErrHelp) || (err == nil && len(positional) > 0 && positional[0] == "help") {
		fmt.Fprint(env.Stdout, repoNavUsage)
		return ExitOK
	}
	if err != nil {
		return reportRepo(env, *jsonOut, failure(CodeUsage, err.Error()))
	}
	if len(positional) == 0 {
		fmt.Fprint(env.Stderr, repoNavUsage)
		return ExitUsage
	}
	operation, ok := navOperations[positional[0]]
	if !ok {
		return reportRepo(env, *jsonOut, failure(CodeUsage, fmt.Sprintf("unknown operation %q; run antra repo nav --help", positional[0])))
	}
	request := repository.NavRequest{Operation: operation, Query: *query, JSON: *jsonOut}
	searching := operation == repository.Symbols && *query != ""
	if searching {
		request.Operation = repository.SymbolSearch
	}
	if searching && len(positional) != 1 || !searching && (len(positional) != 2 || *query != "") {
		return reportRepo(env, *jsonOut, failure(CodeUsage, "wrong arguments; run antra repo nav --help"))
	}
	if !searching {
		request.Target = positional[1]
	}
	request.Dir, err = os.Getwd()
	if err != nil {
		return reportRepo(env, *jsonOut, failure(CodeInternal, "read the working directory: "+err.Error()))
	}
	navigator := repository.Navigator{Providers: repository.Providers()}
	result, err := navigator.Navigate(ctx, request)
	if err != nil {
		return reportRepo(env, *jsonOut, repositoryError(err))
	}
	fmt.Fprint(env.Stdout, result.Encode(*jsonOut))
	return ExitOK
}

func reportRepo(env IO, asJSON bool, e *Error) int {
	if asJSON {
		writeResult(env.Stdout, errorEnvelope{Error: e})
	} else {
		fmt.Fprintf(env.Stderr, "antra: %s\n", e.Message)
	}
	return ExitCode(e.Code)
}

// repositoryError translates a repository service error into a CLI error.
func repositoryError(err error) *Error {
	if errors.Is(err, repository.ErrUsage) || errors.Is(err, repository.ErrNotWorktree) {
		return failure(CodeUsage, err.Error())
	}
	if errors.Is(err, repository.ErrTarget) {
		return failure(CodeInvalid, err.Error())
	}
	if errors.Is(err, repository.ErrNoProvider) {
		return failure(CodeNotFound, err.Error())
	}
	if errors.Is(err, repository.ErrProviderMissing) || errors.Is(err, repository.ErrBuildCache) || errors.Is(err, repository.ErrProvider) {
		return failure(CodeUnavailable, err.Error())
	}
	if errors.Is(err, repository.ErrTimeout) {
		return failure(CodeTimeout, err.Error())
	}
	if errors.Is(err, context.Canceled) {
		return failure(CodeCanceled, "the command was canceled")
	}
	return failure(CodeInternal, err.Error())
}
