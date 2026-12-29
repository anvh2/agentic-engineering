package repository

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/pathrules"
)

const (
	// maxProviderOutput stops a provider that keeps printing.
	maxProviderOutput = 4 << 20
	providerGrace     = 500 * time.Millisecond
	maxProviderError  = 600
	// runtimeWorktrees holds other worktrees below a repository's root.
	runtimeWorktrees = ".worktrees"

	textSearch = "search the text with rg or your Grep tool instead"
)

var errOutputLimit = errors.New("the provider printed more than the output limit")

// NavRequest asks one navigation question about the worktree that holds Dir.
type NavRequest struct {
	Operation Operation
	// Dir is the caller's directory; a relative file is resolved against it.
	Dir string
	// Target is file:line:column, or a file for Symbols.
	Target string
	// Query is the text SymbolSearch looks for.
	Query string
	JSON  bool
}

// Location is a range in a file of the worktree. Lines and columns count from
// 1; columns count bytes.
type Location struct {
	Path      string `json:"path"`
	Line      int    `json:"line"`
	Column    int    `json:"column"`
	EndLine   int    `json:"end_line"`
	EndColumn int    `json:"end_column"`
	Name      string `json:"name,omitempty"`
	Kind      string `json:"kind,omitempty"`
}

// NavResult is the answer to a navigation question.
type NavResult struct {
	Operation Operation  `json:"operation"`
	Provider  string     `json:"provider"`
	Worktree  string     `json:"worktree"`
	Locations []Location `json:"locations"`
	// Outside counts the locations outside the worktree, which are not listed.
	Outside int `json:"outside_worktree"`
	// Omitted counts the locations the output limit left out.
	Omitted int `json:"omitted"`
	// Stopped reports that the provider was stopped for printing too much, so
	// the counts are a lower bound.
	Stopped bool `json:"stopped"`
}

func (l Location) line() string {
	text := fmt.Sprintf("%s:%d:%d-%d:%d", l.Path, l.Line, l.Column, l.EndLine, l.EndColumn)
	if l.Name != "" {
		text += " " + l.Kind + " " + l.Name
	}
	return text
}

// Encode renders the answer as compact JSON or as text.
func (r NavResult) Encode(asJSON bool) string {
	if asJSON {
		encoded, _ := json.Marshal(r)
		return string(encoded) + "\n"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s in %s: %d locations\n", r.Provider, r.Operation, r.Worktree, len(r.Locations))
	for _, location := range r.Locations {
		b.WriteString(location.line() + "\n")
	}
	if r.Outside > 0 {
		fmt.Fprintf(&b, "%d locations outside the worktree are not listed\n", r.Outside)
	}
	if r.Omitted > 0 {
		fmt.Fprintf(&b, "truncated: %d more locations\n", r.Omitted)
	}
	if r.Stopped {
		b.WriteString("truncated: the provider was stopped after too much output; there may be more\n")
	}
	return b.String()
}

// Navigator answers navigation questions with the providers it holds.
type Navigator struct {
	Providers []Provider
	// Timeout bounds one question; zero means NavTimeout.
	Timeout time.Duration
}

// job is one provider run.
type job struct {
	provider Provider
	command  Command
	// dir is the module directory the provider runs in.
	dir  string
	args []string
	// file and seen are the input file, relative to the worktree, and what it
	// was before the run.
	file string
	seen os.FileInfo
}

// Navigate runs the matching provider once. The provider and every process it
// started have ended when it returns.
func (n Navigator) Navigate(ctx context.Context, request NavRequest) (NavResult, error) {
	limit := n.Timeout
	if limit <= 0 {
		limit = NavTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	root, scope, err := locate(ctx, request.Dir)
	if ctx.Err() != nil {
		return NavResult{}, ended(ctx, "the navigation", limit)
	}
	if err != nil {
		return NavResult{}, err
	}
	run, err := n.prepare(ctx, root, scope, request)
	if ctx.Err() != nil {
		return NavResult{}, ended(ctx, "the navigation", limit)
	}
	if err != nil {
		return NavResult{}, err
	}
	name := run.provider.Executable
	binary, err := agent.LookPath(name)
	if err != nil {
		return NavResult{}, fmt.Errorf("%w: %s was not found on PATH; %s", ErrProviderMissing, name, textSearch)
	}
	inherited := map[string]string{}
	for _, key := range run.provider.Env {
		if value, ok := os.LookupEnv(key); ok {
			inherited[key] = value
		}
	}
	maps.Copy(inherited, run.provider.Set)

	runCtx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	collected := &collector{
		job:      run,
		root:     root,
		asJSON:   request.JSON,
		stop:     stop,
		resolved: map[string]string{},
		result: NavResult{
			Operation: request.Operation,
			Provider:  name,
			Worktree:  root,
			Locations: []Location{},
		},
	}
	process := agent.ProcessSpec{
		Path:       binary,
		Args:       run.args,
		Env:        agent.CleanEnv(inherited),
		Dir:        run.dir,
		OnLine:     collected.line,
		Grace:      providerGrace,
		SweepGroup: true,
	}
	outcome, err := agent.RunProcess(runCtx, process)
	result := collected.result
	if result.Stopped {
		return result, nil
	}
	if outcome.Interrupted {
		return NavResult{}, ended(ctx, name+" (a first run on an empty build cache is slow; "+textSearch+")", limit)
	}
	if err != nil {
		return NavResult{}, fmt.Errorf("%w: run %s: %w; %s", ErrProvider, name, err, textSearch)
	}
	nothing := len(result.Locations)+result.Outside == 0
	cache := run.provider.CacheFailure
	if (outcome.ExitCode != 0 || nothing) && cache != nil && cache.MatchString(outcome.StderrTail) {
		return NavResult{}, fmt.Errorf("%w: set GOCACHE to a writable directory and retry, or %s", ErrBuildCache, textSearch)
	}
	if outcome.ExitCode != 0 {
		return NavResult{}, fmt.Errorf("%w: %s exited with %d: %s; %s", ErrProvider, name, outcome.ExitCode, explain(name, outcome.StderrTail), textSearch)
	}
	if collected.matched == 0 && collected.printed > 0 {
		return NavResult{}, fmt.Errorf("%w: %s printed output Antra could not read; %s", ErrProvider, name, textSearch)
	}
	if run.seen != nil {
		now, err := os.Lstat(filepath.Join(root, run.file))
		// A link can get the inode number of the file it replaced, so the type
		// is compared too.
		if err != nil || !now.Mode().IsRegular() || !os.SameFile(run.seen, now) {
			return NavResult{}, fmt.Errorf("%w: %s was replaced during the run; retry", ErrTarget, run.file)
		}
	}
	return result, nil
}

// explain picks what a failed provider said about itself.
func explain(executable, stderr string) string {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	own := slices.DeleteFunc(slices.Clone(lines), func(line string) bool { return !strings.HasPrefix(line, executable+":") })
	if len(own) == 0 {
		own = lines
	}
	text := strings.Join(own[max(len(own)-3, 0):], " ")
	if len(text) > maxProviderError {
		text = strings.ToValidUTF8(text[:maxProviderError], "") + "…"
	}
	if text == "" {
		return "it gave no reason"
	}
	return text
}

// prepare resolves the question to a provider, its module directory and its
// arguments. scope is the caller's directory below root.
func (n Navigator) prepare(ctx context.Context, root, scope string, request NavRequest) (job, error) {
	reader, err := openTree(root)
	if err != nil {
		return job{}, fmt.Errorf("%w: %s", ErrNotWorktree, root)
	}
	defer func() { _ = reader.Close() }()
	if request.Operation == SymbolSearch {
		return n.prepareSearch(ctx, reader, root, scope, request)
	}

	target, line, column := request.Target, "", ""
	if request.Operation != Symbols {
		target, line, column, err = splitPosition(request.Target)
		if err != nil {
			return job{}, err
		}
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(root, filepath.FromSlash(scope), target)
	}
	real, err := filepath.EvalSymlinks(target)
	if err != nil {
		return job{}, fmt.Errorf("%w: %s does not exist", ErrTarget, request.Target)
	}
	relative, ok := insideWorktree(root, real)
	if !ok {
		return job{}, fmt.Errorf("%w: %s is outside the worktree %s", ErrTarget, request.Target, root)
	}
	info, ok := reader.stat(relative)
	if !ok {
		return job{}, fmt.Errorf("%w: %s is not a regular file", ErrTarget, request.Target)
	}
	for _, provider := range n.Providers {
		command, ok := provider.Commands[request.Operation]
		if !ok || !slices.Contains(provider.Extensions, path.Ext(relative)) {
			continue
		}
		module, ok := moduleAbove(reader, path.Dir(relative), provider.Marker)
		if !ok {
			return job{}, fmt.Errorf("%w: no %s at or above %s; %s", ErrNoProvider, provider.Marker, relative, textSearch)
		}
		run := job{
			provider: provider,
			command:  command,
			dir:      filepath.Join(root, filepath.FromSlash(module)),
			args:     arguments(command, real, line, column, ""),
			file:     relative,
		}
		if request.Operation == Symbols {
			run.seen = info
		}
		return run, nil
	}
	return job{}, fmt.Errorf("%w: no provider navigates %s; %s", ErrNoProvider, relative, textSearch)
}

// prepareSearch finds the module a symbol search runs in: the caller's, or the
// only one of the worktree.
func (n Navigator) prepareSearch(ctx context.Context, reader *tree, root, scope string, request NavRequest) (job, error) {
	if strings.TrimSpace(request.Query) == "" || strings.HasPrefix(request.Query, "-") {
		return job{}, fmt.Errorf("%w: the query must not be empty or start with a dash", ErrUsage)
	}
	for _, provider := range n.Providers {
		command, ok := provider.Commands[request.Operation]
		if !ok {
			continue
		}
		module, ok := moduleAbove(reader, cmp.Or(scope, "."), provider.Marker)
		if !ok {
			var markers []string
			err := workspace.ListFiles(ctx, root, func(file string) {
				if path.Base(file) == provider.Marker && pathrules.PathAllowed(file) {
					markers = append(markers, file)
				}
			})
			if err != nil {
				return job{}, err
			}
			slices.Sort(markers)
			var modules []string
			for _, file := range slices.Compact(markers) {
				if _, regular := reader.stat(file); regular {
					modules = append(modules, path.Dir(file))
				}
			}
			if len(modules) > 1 {
				return job{}, fmt.Errorf("%w: the worktree has several %s modules (%s); run the command inside one", ErrNoProvider, provider.Language, strings.Join(modules[:min(len(modules), 5)], ", "))
			}
			if len(modules) == 0 {
				continue
			}
			module = modules[0]
		}
		return job{
			provider: provider,
			command:  command,
			dir:      filepath.Join(root, filepath.FromSlash(module)),
			args:     arguments(command, "", "", "", request.Query),
		}, nil
	}
	return job{}, fmt.Errorf("%w: the worktree has no module a provider knows; %s", ErrNoProvider, textSearch)
}

func moduleAbove(reader *tree, dir, marker string) (string, bool) {
	for {
		if _, ok := reader.stat(path.Join(dir, marker)); ok {
			return dir, true
		}
		if dir == "." {
			return "", false
		}
		dir = path.Dir(dir)
	}
}

func arguments(command Command, file, line, column, query string) []string {
	replace := strings.NewReplacer("{file}", file, "{line}", line, "{column}", column, "{query}", query)
	args := make([]string, len(command.Args))
	for i, arg := range command.Args {
		args[i] = replace.Replace(arg)
	}
	return args
}

// splitPosition reads file:line:column.
func splitPosition(target string) (file, line, column string, err error) {
	rest, column, ok := cutLast(target)
	if ok {
		file, line, ok = cutLast(rest)
	}
	if !ok || file == "" || !positive(line) || !positive(column) {
		return "", "", "", fmt.Errorf("%w: give the position as <file:line:column>, both counted from 1", ErrUsage)
	}
	return file, line, column, nil
}

func cutLast(text string) (before, after string, found bool) {
	i := strings.LastIndexByte(text, ':')
	if i < 0 {
		return "", "", false
	}
	return text[:i], text[i+1:], true
}

func positive(number string) bool {
	n, err := strconv.Atoi(number)
	return err == nil && n > 0
}

// insideWorktree returns real, a path with links resolved, relative to root.
// Other worktrees kept below root are outside.
func insideWorktree(root, real string) (string, bool) {
	relative, err := filepath.Rel(root, real)
	if err != nil || !filepath.IsLocal(relative) {
		return "", false
	}
	slashed := filepath.ToSlash(relative)
	first, _, _ := strings.Cut(slashed, "/")
	if first == runtimeWorktrees {
		return "", false
	}
	return slashed, true
}

// collector turns the provider's output lines into locations within the limits.
type collector struct {
	job      job
	root     string
	asJSON   bool
	stop     context.CancelCauseFunc
	result   NavResult
	parents  []string
	resolved map[string]string
	// printed and matched count the output bytes and the location lines.
	printed, matched int
	used             int
}

func (c *collector) line(raw []byte) {
	if c.result.Stopped {
		return
	}
	c.printed += len(raw) + 1
	if c.printed > maxProviderOutput {
		c.result.Stopped = true
		c.stop(errOutputLimit)
		return
	}
	pattern := c.job.command.Line
	found := pattern.FindStringSubmatch(string(raw))
	if found == nil || (c.job.command.FirstOnly && c.matched > 0) {
		return
	}
	c.matched++
	group := func(name string) string {
		if i := pattern.SubexpIndex(name); i >= 0 {
			return found[i]
		}
		return ""
	}
	location := Location{Path: c.job.file, Name: group("name"), Kind: group("kind")}
	location.Line, _ = strconv.Atoi(group("line"))
	location.Column, _ = strconv.Atoi(group("column"))
	location.EndLine, _ = strconv.Atoi(group("end_line"))
	location.EndColumn, _ = strconv.Atoi(group("end_column"))
	if location.EndLine == 0 {
		location.EndLine = location.Line
	}
	if location.EndColumn == 0 {
		location.EndColumn = location.Column
	}
	if pattern.SubexpIndex("indent") >= 0 {
		// A nested symbol is named after the symbols above it.
		level := min(len(group("indent")), len(c.parents))
		if level > 0 {
			location.Name = c.parents[level-1] + "." + location.Name
		}
		c.parents = append(c.parents[:level], location.Name)
	}
	if pattern.SubexpIndex("path") >= 0 {
		relative, ok := c.relative(group("path"))
		if !ok {
			c.result.Outside++
			return
		}
		location.Path = relative
	}
	location.Path, location.Name = agent.Redact(location.Path, ""), agent.Redact(location.Name, "")
	size := len(location.line()) + 1
	if c.asJSON {
		encoded, _ := json.Marshal(location)
		size = len(encoded) + 1
	}
	// The rest of the answer, with the worktree's path, takes part of the limit.
	room := MaxNavBytes - len(c.root) - 512
	if c.result.Omitted > 0 || len(c.result.Locations) >= MaxLocations || c.used+size > room {
		c.result.Omitted++
		return
	}
	c.used += size
	c.result.Locations = append(c.result.Locations, location)
}

// relative resolves a path the provider printed, following links, so a link
// that leads out of the worktree counts as outside.
func (c *collector) relative(printed string) (string, bool) {
	if relative, ok := c.resolved[printed]; ok {
		return relative, relative != ""
	}
	absolute := printed
	if !filepath.IsAbs(absolute) {
		absolute = filepath.Join(c.job.dir, absolute)
	}
	relative, inside := "", false
	real, err := filepath.EvalSymlinks(absolute)
	if err == nil {
		relative, inside = insideWorktree(c.root, real)
	}
	c.resolved[printed] = relative
	return relative, inside
}
