package mockisolation

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// tools lists the files that start only developer tools, never a harness. A new
// file that starts processes must either guard them or be added here on review.
var tools = map[string]string{
	"internal/verification/executor.go":                       "reviewed verification commands and git",
	"internal/external/workspace/workspace.go":                "git",
	"internal/external/github/git.go":                         "git",
	"internal/external/registry/golang.go":                    "go",
	"internal/external/remote/github.go":                      "gh, replaced by a refusing provider in mock builds",
	"internal/external/agent/searchpath.go":                   "the login shell, to read PATH",
	"internal/service/execution/runtime/environment/check.go": "go and node version probes",
	"cmd/process_watcher.go":                                  "the application's own binary, as the process watcher",
}

// TestEveryHarnessLaunchSiteIsGuarded fails when a function starts a process
// without first asking whether this build may start a harness.
func TestEveryHarnessLaunchSiteIsGuarded(t *testing.T) {
	root := filepath.Join("..", "..")
	guarded := 0
	for _, top := range []string{"cmd", "config", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return walkErr
			}
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			files := token.NewFileSet()
			file, err := parser.ParseFile(files, path, nil, 0)
			if err != nil {
				return err
			}
			for _, declaration := range file.Decls {
				function, ok := declaration.(*ast.FuncDecl)
				if !ok || function.Body == nil {
					continue
				}
				var launch, guard token.Pos
				ast.Inspect(function.Body, func(node ast.Node) bool {
					call, ok := node.(*ast.CallExpr)
					if !ok {
						return true
					}
					name := callName(call)
					if (name == "exec.Command" || name == "exec.CommandContext" || name == "os.StartProcess" || name == "syscall.Exec") && launch == token.NoPos {
						launch = call.Pos()
					}
					if strings.HasSuffix(name, "NativeLaunchAllowed") && guard == token.NoPos {
						guard = call.Pos()
					}
					return true
				})
				if launch == token.NoPos {
					continue
				}
				if guard != token.NoPos && guard < launch {
					guarded++
					continue
				}
				if _, ok := tools[filepath.ToSlash(relative)]; !ok {
					t.Errorf("%s: %s starts a process without NativeLaunchAllowed", relative, function.Name.Name)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("inspect %s: %v", top, err)
		}
	}
	// RunProcess, ACP session and probe, CLI version, CLI probe and the
	// terminal.
	if guarded < 6 {
		t.Fatalf("found %d guarded launch sites, want at least 6", guarded)
	}
}

func callName(call *ast.CallExpr) string {
	switch function := call.Fun.(type) {
	case *ast.Ident:
		return function.Name
	case *ast.SelectorExpr:
		if receiver, ok := function.X.(*ast.Ident); ok {
			return receiver.Name + "." + function.Sel.Name
		}
	}
	return ""
}
