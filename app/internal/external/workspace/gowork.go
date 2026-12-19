package workspace

import (
	"fmt"
	"go/version"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/mod/modfile"
)

// GoWork returns a go.work that joins the Go modules of an issue's worktrees,
// so a build in one repository uses the other repositories' worktrees, with
// the issue's changes, instead of their canonical checkouts or the module
// cache. A relative replace such as "../lib" also breaks inside a worktree,
// which sits under <repo>/.worktrees/, and the workspace repairs it.
//
// It returns nil when there is nothing to join: fewer than two of the dirs
// hold a module, a dir already has its own go.work, two modules share a
// path, or a go.mod cannot be read. It also returns nil when a module
// vendors its dependencies or GOFLAGS sets -mod: Go ignores vendor/ in
// workspace mode and refuses -mod=mod there, so a repository that built
// offline would need the module cache or the network instead.
func GoWork(dirs []string) []byte {
	if strings.Contains(os.Getenv("GOFLAGS"), "-mod=") {
		return nil
	}
	type module struct{ dir, path, goVersion string }
	var modules []module
	contributing := 0
	for _, root := range dirs {
		// A process started here sees the resolved directory, not a symlinked
		// name for it, so go.work must name the resolved one or Go finds the
		// working directory outside every module of the workspace.
		resolved, err := filepath.EvalSymlinks(root)
		if err != nil {
			return nil
		}
		root = resolved
		if _, err := os.Stat(filepath.Join(root, "go.work")); err == nil {
			return nil
		}
		found := 0
		visited := 0
		failed := false
		_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				if entry != nil && entry.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if !entry.IsDir() {
				return nil
			}
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return fs.SkipDir
			}
			if relative != "." {
				name := entry.Name()
				if strings.HasPrefix(name, ".") || name == "vendor" || name == "node_modules" || name == "testdata" ||
					strings.Count(relative, string(filepath.Separator)) >= seedDepth {
					return fs.SkipDir
				}
			}
			if visited++; visited > seedScan {
				return fs.SkipAll
			}
			raw, err := os.ReadFile(filepath.Join(path, "go.mod"))
			if err != nil {
				return nil
			}
			file, err := modfile.ParseLax(filepath.Join(path, "go.mod"), raw, nil)
			if err != nil || file.Module == nil {
				failed = true
				return fs.SkipAll
			}
			if _, err := os.Stat(filepath.Join(path, "vendor", "modules.txt")); err == nil {
				failed = true
				return fs.SkipAll
			}
			goVersion := ""
			if file.Go != nil {
				goVersion = file.Go.Version
			}
			modules = append(modules, module{dir: path, path: file.Module.Mod.Path, goVersion: goVersion})
			found++
			return nil
		})
		if failed {
			return nil
		}
		if found > 0 {
			contributing++
		}
	}
	if contributing < 2 {
		return nil
	}
	paths := map[string]bool{}
	highest := "1.18" // the first Go release with workspaces
	for _, m := range modules {
		if paths[m.path] {
			return nil
		}
		paths[m.path] = true
		if m.goVersion != "" && version.Compare("go"+m.goVersion, "go"+highest) > 0 {
			highest = m.goVersion
		}
	}
	slices.SortFunc(modules, func(a, b module) int { return strings.Compare(a.dir, b.dir) })
	var b strings.Builder
	fmt.Fprintf(&b, "// Written by Antra for this issue's worktrees; not part of any repository.\n\ngo %s\n\nuse (\n", highest)
	for _, m := range modules {
		fmt.Fprintf(&b, "\t%s\n", strconv.Quote(m.dir))
	}
	b.WriteString(")\n")
	return []byte(b.String())
}
