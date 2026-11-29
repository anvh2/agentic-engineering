package architecture_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/anvh2/agentic-engineering/app/"

func TestProductionDependencyBoundaries(t *testing.T) {
	// Enumerating source imports also covers files gated by build tags.
	root := filepath.Join("..", "..")
	for _, dir := range []string{"cmd", "internal"} {
		checkImports(t, root, dir)
	}
}

func checkImports(t *testing.T, root, dir string) {
	t.Helper()
	err := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		location, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		source := strings.TrimPrefix(filepath.ToSlash(location), "internal/")
		if layer(source) == "testsupport" {
			return nil
		}
		imports, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, decl := range imports.Imports {
			target, err := strconv.Unquote(decl.Path.Value)
			if err != nil {
				return err
			}
			if !allowed(source, target) {
				t.Errorf("%s imports %s across a production layer boundary", path, target)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func layer(pkg string) string {
	level, _, _ := strings.Cut(pkg, "/")
	return level
}

func allowed(source, importPath string) bool {
	switch {
	case importPath == "database/sql" || strings.HasPrefix(importPath, "modernc.org/sqlite"):
		return layer(source) == "store"
	case strings.HasPrefix(importPath, "github.com/wailsapp/wails/"):
		return layer(source) == "handler" || source == "cmd/desktop"
	case strings.HasPrefix(importPath, "github.com/modelcontextprotocol/go-sdk/"):
		return source == "handler/mcp"
	case importPath == "github.com/coder/acp-go-sdk":
		return source == "external/acpclient"
	}
	target, isLocal := strings.CutPrefix(importPath, module+"internal/")
	if !isLocal {
		if importPath == module+"config" || importPath == module+"frontend" {
			return source == "cmd/desktop"
		}
		return !strings.HasPrefix(importPath, module)
	}
	switch layer(source) {
	case "cmd":
		return layer(target) == "handler" || layer(target) == "service" || layer(target) == "external" || layer(target) == "store" || layer(target) == "models"
	case "handler":
		return layer(target) == "service" || layer(target) == "models"
	case "service":
		if layer(target) == "service" {
			return serviceOrder(source) > serviceOrder(target)
		}
		return target == "store" || layer(target) == "models" || layer(target) == "external"
	case "store":
		return target == "store" || layer(target) == "models"
	case "external":
		return layer(target) == "models" || target == "external/agent"
	case "models":
		return layer(target) == "models"
	default:
		return false
	}
}

func serviceOrder(pkg string) int {
	switch pkg {
	case "service/issues":
		return 3
	case "service/chat", "service/collaboration":
		return 2
	case "service/core", "service/team", "service/knowledge":
		return 1
	default:
		return 0
	}
}
