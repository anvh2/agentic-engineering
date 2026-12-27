package repository

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/mod/modfile"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/pathrules"
)

const (
	maxMarkerBytes = 1 << 20
	maxModuleName  = 200
	// maxKeptChanges is more uncommitted files than the largest output holds,
	// at 8 bytes or more each; the others are only counted.
	maxKeptChanges = MaxMapBytes / 8
)

// MapRequest asks for the map of the worktrees that hold Dirs.
type MapRequest struct {
	// Dirs are directories in Git worktrees. A directory below a worktree's
	// root limits that section to it.
	Dirs  []string
	Depth int
	// MaxBytes bounds the output in the form JSON selects.
	MaxBytes int
	JSON     bool
}

// Module is a directory with a build marker such as go.mod.
type Module struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
}

// Change is one uncommitted path.
type Change struct {
	Status string `json:"status"`
	Path   string `json:"path"`
}

// Directory is a directory and the number of files below it.
type Directory struct {
	Path  string `json:"path"`
	Files int    `json:"files"`
}

// Section is the map of one worktree.
type Section struct {
	Root        string      `json:"root"`
	Scope       string      `json:"scope,omitempty"`
	Branch      string      `json:"branch,omitempty"`
	Commit      string      `json:"commit,omitempty"`
	Dirty       bool        `json:"dirty"`
	Changed     int         `json:"changed"`
	Hidden      int         `json:"hidden_changes"`
	Files       int         `json:"files"`
	Modules     []Module    `json:"modules,omitempty"`
	EntryPoints []string    `json:"entry_points,omitempty"`
	Changes     []Change    `json:"uncommitted,omitempty"`
	Directories []Directory `json:"directories,omitempty"`
	// Omitted counts the entries an output limit left out.
	Omitted int `json:"omitted"`
}

// Map is the map of every requested worktree.
type Map struct {
	Worktrees        []Section `json:"worktrees"`
	OmittedWorktrees int       `json:"omitted_worktrees,omitempty"`
}

// Encode renders the map as compact JSON or as text.
func (m Map) Encode(asJSON bool) string {
	if asJSON {
		encoded, _ := json.Marshal(m)
		return string(encoded) + "\n"
	}
	var b strings.Builder
	for i, section := range m.Worktrees {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(section.header())
		writeList(&b, "modules", section.Modules, Module.line)
		writeList(&b, "entry points", section.EntryPoints, entryLine)
		writeList(&b, "uncommitted", section.Changes, Change.line)
		writeList(&b, "directories (files)", section.Directories, Directory.line)
		if section.Omitted > 0 {
			fmt.Fprintf(&b, "  truncated: %d entries omitted; raise --max-bytes or name a --dir\n", section.Omitted)
		}
	}
	if m.OmittedWorktrees > 0 {
		fmt.Fprintf(&b, "truncated: %d worktrees not shown; raise --max-bytes or name a --dir\n", m.OmittedWorktrees)
	}
	return b.String()
}

func (s Section) header() string {
	var b strings.Builder
	fmt.Fprintf(&b, "worktree %s\n", s.Root)
	if s.Scope != "" {
		fmt.Fprintf(&b, "  scope %s/\n", s.Scope)
	}
	state := "clean"
	if s.Dirty {
		state = fmt.Sprintf("dirty (%d changed)", s.Changed)
	}
	if s.Hidden > 0 {
		state += fmt.Sprintf(", %d of them hidden", s.Hidden)
	}
	fmt.Fprintf(&b, "  branch %s  commit %.12s  %s\n  files %d\n", cmp.Or(s.Branch, "(detached)"), cmp.Or(s.Commit, "(none)"), state, s.Files)
	return b.String()
}

// entries counts what the section lists.
func (s Section) entries() int {
	return len(s.Modules) + len(s.EntryPoints) + len(s.Changes) + len(s.Directories)
}

func (m Module) line() string {
	return strings.TrimSpace("    " + m.Path + " " + m.Kind + " " + m.Name)
}

func (c Change) line() string { return c.Status + " " + c.Path }

func (d Directory) line() string { return fmt.Sprintf("%s %d", d.Path, d.Files) }

func entryLine(entry string) string { return entry }

func writeList[T any](b *strings.Builder, title string, items []T, line func(T) string) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(b, "  %s:\n", title)
	for _, item := range items {
		fmt.Fprintf(b, "    %s\n", strings.TrimSpace(line(item)))
	}
}

// ReadMap reads the map of the worktrees that hold the requested directories,
// within MapTimeout and the request's output limit.
func ReadMap(ctx context.Context, request MapRequest) (Map, error) {
	if len(request.Dirs) == 0 || len(request.Dirs) > MaxMapDirs {
		return Map{}, fmt.Errorf("%w: name between 1 and %d directories", ErrUsage, MaxMapDirs)
	}
	if request.Depth < 1 || request.Depth > MaxMapDepth {
		return Map{}, fmt.Errorf("%w: --depth must be between 1 and %d", ErrUsage, MaxMapDepth)
	}
	if request.MaxBytes < MinMapBytes || request.MaxBytes > MaxMapBytes {
		return Map{}, fmt.Errorf("%w: --max-bytes must be between %d and %d", ErrUsage, MinMapBytes, MaxMapBytes)
	}
	ctx, cancel := context.WithTimeout(ctx, MapTimeout)
	defer cancel()
	var sections []Section
	seen := map[[2]string]bool{}
	for _, dir := range request.Dirs {
		root, scope, err := locate(ctx, dir)
		if ctx.Err() != nil {
			return Map{}, ended(ctx, "the repository map", MapTimeout)
		}
		if err != nil {
			return Map{}, err
		}
		if seen[[2]string{root, scope}] {
			continue
		}
		seen[[2]string{root, scope}] = true
		section, err := readSection(ctx, root, scope, request.Depth)
		if ctx.Err() != nil {
			return Map{}, ended(ctx, "the repository map", MapTimeout)
		}
		if err != nil {
			return Map{}, err
		}
		sections = append(sections, section)
	}
	return fit(sections, request.MaxBytes, request.JSON), nil
}

// locate returns the root of the worktree that holds dir, with links resolved,
// and dir's path below it.
func locate(ctx context.Context, dir string) (root, scope string, err error) {
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return "", "", fmt.Errorf("%w: %s: %w", ErrNotWorktree, dir, err)
	}
	real, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", "", fmt.Errorf("%w: %s does not exist", ErrNotWorktree, dir)
	}
	info, err := os.Stat(real)
	if err != nil || !info.IsDir() {
		return "", "", fmt.Errorf("%w: %s is not a directory", ErrNotWorktree, dir)
	}
	top, err := workspace.WorkTree(ctx, real)
	if errors.Is(err, workspace.ErrNoWorkTree) {
		return "", "", fmt.Errorf("%w: %s", ErrNotWorktree, dir)
	}
	if err != nil {
		return "", "", err
	}
	root, err = filepath.EvalSymlinks(top)
	if err != nil {
		return "", "", fmt.Errorf("%w: %s", ErrNotWorktree, dir)
	}
	relative, err := filepath.Rel(root, real)
	if err != nil || !filepath.IsLocal(relative) {
		return "", "", fmt.Errorf("%w: %s", ErrNotWorktree, dir)
	}
	if relative == "." {
		return root, "", nil
	}
	return root, filepath.ToSlash(relative), nil
}

func readSection(ctx context.Context, root, scope string, depth int) (Section, error) {
	section := Section{Root: root, Scope: scope}
	status, err := workspace.WorkTreeStatus(ctx, root, section.addChange)
	if err != nil {
		return section, err
	}
	section.Branch, section.Commit = agent.Redact(status.Branch, ""), status.Head
	section.Dirty = section.Changed > 0
	var files []string
	err = workspace.ListFiles(ctx, root, func(file string) {
		if within(file, scope) && shown(file) {
			files = append(files, file)
		}
	})
	if err != nil {
		return section, err
	}
	// Sorting brings the stages of an unmerged path together.
	slices.Sort(files)
	files = slices.Compact(files)
	reader, err := openTree(root)
	if err != nil {
		return section, fmt.Errorf("%w: %s", ErrNotWorktree, root)
	}
	defer func() { _ = reader.Close() }()
	scopeDepth := 0
	if scope != "" {
		scopeDepth = strings.Count(scope, "/") + 1
	}
	counts := map[string]int{}
	for _, file := range files {
		if ctx.Err() != nil {
			return section, ctx.Err()
		}
		info, ok := reader.stat(file)
		if !ok {
			continue
		}
		section.Files++
		parts := strings.Split(file, "/")
		for level := scopeDepth + 1; level < len(parts) && level <= scopeDepth+depth; level++ {
			counts[strings.Join(parts[:level], "/")+"/"]++
		}
		if module, ok := moduleAt(reader, file, info); ok {
			section.Modules = append(section.Modules, module)
		}
		if isEntryPoint(reader, file, info) {
			section.EntryPoints = append(section.EntryPoints, file)
		}
	}
	for dir, n := range counts {
		section.Directories = append(section.Directories, Directory{Path: dir, Files: n})
	}
	// Shallow directories come first, so a limit drops the deepest.
	slices.SortFunc(section.Directories, func(a, b Directory) int {
		return cmp.Or(cmp.Compare(strings.Count(a.Path, "/"), strings.Count(b.Path, "/")), cmp.Compare(a.Path, b.Path))
	})
	return section, nil
}

// addChange counts one changed path of the worktree, and lists it when it may
// be shown and is in the section's scope.
func (s *Section) addChange(entry workspace.StatusEntry) {
	// With every untracked file listed, only a nested checkout is shown as a
	// directory. It is another worktree, not a change of this one.
	if strings.HasSuffix(entry.Path, "/") {
		return
	}
	s.Changed++
	if !shown(entry.Path) || (entry.Original != "" && !shown(entry.Original)) {
		s.Hidden++
		return
	}
	if !within(entry.Path, s.Scope) {
		return
	}
	if len(s.Changes) >= maxKeptChanges {
		s.Omitted++
		return
	}
	s.Changes = append(s.Changes, Change{Status: changeStatus(entry.Index, entry.Worktree), Path: entry.Path})
}

// shown reports whether a path may be in the map. A name that holds a secret
// in a known format is left out like a secret file.
func shown(file string) bool {
	return pathrules.PathAllowed(file) && agent.Redact(file, "") == file
}

func within(file, scope string) bool {
	return scope == "" || strings.HasPrefix(file, scope+"/")
}

// changeStatus names porcelain status letters.
func changeStatus(index, worktree byte) string {
	if index == '?' {
		return "untracked"
	}
	if index == 'U' || worktree == 'U' || (index == worktree && (index == 'A' || index == 'D')) {
		return "conflicted"
	}
	if index == 'D' || worktree == 'D' {
		return "deleted"
	}
	if index == 'A' {
		return "added"
	}
	if index == 'R' || index == 'C' {
		return "renamed"
	}
	return "modified"
}

// moduleMarkers are the files that make their directory a module.
var moduleMarkers = map[string]struct {
	kind string
	name func([]byte) string
}{
	"go.mod":         {kind: "go", name: modfile.ModulePath},
	"package.json":   {kind: "npm", name: packageName},
	"Cargo.toml":     {kind: "cargo"},
	"pyproject.toml": {kind: "python"},
}

func packageName(content []byte) string {
	var manifest struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(content, &manifest); err != nil {
		return ""
	}
	return manifest.Name
}

func moduleAt(reader *tree, file string, info fs.FileInfo) (Module, bool) {
	marker, ok := moduleMarkers[path.Base(file)]
	if !ok {
		return Module{}, false
	}
	module := Module{Path: path.Dir(file) + "/", Kind: marker.kind}
	if marker.name == nil {
		return module, true
	}
	content, ok := reader.read(file, info, maxMarkerBytes)
	if !ok {
		return module, true
	}
	// A name is the file's own text: keep it to one printable line.
	name := marker.name(content)
	if len(name) <= maxModuleName && !strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) {
		module.Name = name
	}
	return module, true
}

// sourceEntryPoints are the conventional starting files of a src directory.
var sourceEntryPoints = []string{"main.rs", "main.ts", "main.tsx", "main.js", "index.ts", "index.tsx", "index.js"}

func isEntryPoint(reader *tree, file string, info fs.FileInfo) bool {
	name := path.Base(file)
	if name == "__main__.py" {
		return true
	}
	if path.Base(path.Dir(file)) == "src" && slices.Contains(sourceEntryPoints, name) {
		return true
	}
	if name != "main.go" {
		return false
	}
	content, ok := reader.read(file, info, maxMarkerBytes)
	if !ok {
		return false
	}
	source, err := parser.ParseFile(token.NewFileSet(), name, content, parser.PackageClauseOnly)
	return err == nil && source.Name.Name == "main"
}

// fit keeps what the output limit holds: every section gets a fair share, and
// within it modules, entry points, uncommitted files and directories get fair
// shares too, so a long list does not push the others out.
func fit(sections []Section, limit int, asJSON bool) Map {
	cost := func(line string, value any) int {
		if asJSON {
			encoded, _ := json.Marshal(value)
			return len(encoded) + 1
		}
		return len("    ") + len(strings.TrimSpace(line)) + 1
	}
	moduleCost := func(m Module) int { return cost(m.line(), m) }
	entryCost := func(e string) int { return cost(e, e) }
	changeCost := func(c Change) int { return cost(c.line(), c) }
	directoryCost := func(d Directory) int { return cost(d.line(), d) }
	demands := make([]int, len(sections))
	headers := make([]int, len(sections))
	lists := make([][]int, len(sections))
	for i, section := range sections {
		empty := section
		empty.Modules, empty.EntryPoints, empty.Changes, empty.Directories = nil, nil, nil, nil
		headers[i] = cost(empty.header(), empty)
		lists[i] = []int{
			total(section.Modules, moduleCost),
			total(section.EntryPoints, entryCost),
			total(section.Changes, changeCost),
			total(section.Directories, directoryCost),
		}
		demands[i] = headers[i] + lists[i][0] + lists[i][1] + lists[i][2] + lists[i][3]
	}
	// The titles and notes are not in the estimate, so the budget shrinks until
	// the rendered output fits.
	for budget := limit; budget > 0; budget -= 128 {
		result := Map{Worktrees: make([]Section, len(sections))}
		for i, given := range shares(demands, budget) {
			section := sections[i]
			room := shares(lists[i], given-headers[i])
			entries := section.entries()
			section.Modules = take(room[0], section.Modules, moduleCost)
			section.EntryPoints = take(room[1], section.EntryPoints, entryCost)
			section.Changes = take(room[2], section.Changes, changeCost)
			section.Directories = slices.Clone(take(room[3], section.Directories, directoryCost))
			section.Omitted += entries - section.entries()
			slices.SortFunc(section.Directories, func(a, b Directory) int { return cmp.Compare(a.Path, b.Path) })
			result.Worktrees[i] = section
		}
		if len(result.Encode(asJSON)) <= limit {
			return result
		}
	}
	// Not even the headers fit: show the worktrees that do.
	result := Map{Worktrees: []Section{}, OmittedWorktrees: len(sections)}
	for _, section := range sections {
		empty := section
		empty.Modules, empty.EntryPoints, empty.Changes, empty.Directories = nil, nil, nil, nil
		empty.Omitted += section.entries()
		next := Map{Worktrees: append(slices.Clone(result.Worktrees), empty), OmittedWorktrees: result.OmittedWorktrees - 1}
		if len(next.Encode(asJSON)) > limit {
			break
		}
		result = next
	}
	return result
}
