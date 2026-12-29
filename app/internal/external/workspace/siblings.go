package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
)

// siblingRefs names the sibling folders of root that its own build files
// point at with a relative path: a go.mod replace such as "../lib" and a
// package.json dependency such as "file:../ui". Only go.mod and package.json
// files at the root and up to seedDepth folders below it count, and only
// paths that leave the repository for a folder beside it.
func siblingRefs(root string) []string {
	var names []string
	add := func(dir, relative string) {
		if !strings.HasPrefix(filepath.ToSlash(relative), "../") {
			return
		}
		target, err := filepath.Rel(filepath.Dir(root), filepath.Join(dir, relative))
		if err != nil {
			return
		}
		name := strings.Split(filepath.ToSlash(target), "/")[0]
		if name == "" || name == "." || name == ".." || name == filepath.Base(root) || slices.Contains(names, name) {
			return
		}
		names = append(names, name)
	}
	visited := 0
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || !entry.IsDir() {
			return nil
		}
		if relative, _ := filepath.Rel(root, path); relative != "." {
			name := entry.Name()
			if strings.HasPrefix(name, ".") || name == "vendor" || name == "node_modules" || name == "testdata" ||
				strings.Count(relative, string(filepath.Separator)) >= seedDepth {
				return filepath.SkipDir
			}
		}
		if visited++; visited > seedScan {
			return filepath.SkipAll
		}
		if raw, err := os.ReadFile(filepath.Join(path, "go.mod")); err == nil {
			if file, err := modfile.Parse("go.mod", raw, nil); err == nil {
				for _, r := range file.Replace {
					if r.New.Version == "" {
						add(path, r.New.Path)
					}
				}
			}
		}
		if raw, err := os.ReadFile(filepath.Join(path, "package.json")); err == nil {
			var manifest map[string]json.RawMessage
			if json.Unmarshal(raw, &manifest) == nil {
				for _, key := range []string{"dependencies", "devDependencies", "optionalDependencies", "peerDependencies"} {
					var deps map[string]string
					if json.Unmarshal(manifest[key], &deps) != nil {
						continue
					}
					for _, spec := range deps {
						for _, prefix := range []string{"file:", "link:", "portal:"} {
							if rest, ok := strings.CutPrefix(spec, prefix); ok {
								add(path, rest)
							}
						}
					}
				}
			}
		}
		return nil
	})
	slices.Sort(names)
	return names
}

// linkCanonicalSiblings puts a link to each sibling checkout that root's
// build files reference beside a new worktree, so "../lib" resolves inside
// the worktree as it does in the canonical checkout. A sibling outside the
// issue's scope stays read-only to agents: the sandbox only lets them write
// in their own worktrees. LinkSiblings later points a link at the sibling's
// issue worktree when that sibling is in scope.
func linkCanonicalSiblings(container, root string) {
	for _, name := range siblingRefs(root) {
		canonical := filepath.Join(filepath.Dir(root), name)
		if info, err := os.Stat(canonical); err != nil || !info.IsDir() {
			continue
		}
		link := filepath.Join(container, name)
		if _, err := os.Lstat(link); err == nil {
			continue
		}
		_ = os.Symlink(canonical, link)
	}
}
