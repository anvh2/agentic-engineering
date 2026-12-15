package tools

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
)

const module = "github.com/anvh2/agentic-engineering/app/"

func dependencyViolations(root string, dirs ...string) ([]string, error) {
	var violations []string
	check := func(path string, entry fs.DirEntry, err error) error {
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
				violations = append(violations, fmt.Sprintf("%s imports %s across a production layer boundary", path, target))
			}
		}
		return nil
	}
	for _, dir := range dirs {
		if err := filepath.WalkDir(filepath.Join(root, dir), check); err != nil {
			return nil, err
		}
	}
	return violations, nil
}

func layer(pkg string) string {
	if strings.HasPrefix(pkg, "service/") && strings.HasSuffix(pkg, "/models") {
		return "contracts"
	}
	level, _, _ := strings.Cut(pkg, "/")
	return level
}

func domain(pkg string) string {
	owner, _, _ := strings.Cut(strings.TrimPrefix(pkg, "service/"), "/")
	return owner
}

func sharedByDomains(pkg string) bool {
	return pkg == "service/observability/tracing" || pkg == "service/observability/budget"
}

func allowed(source, importPath string) bool {
	switch {
	case importPath == "database/sql" || strings.HasPrefix(importPath, "modernc.org/sqlite"):
		return layer(source) == "store"
	case strings.HasPrefix(importPath, "gorm.io/driver/"):
		return layer(source) == "store"
	case importPath == "gorm.io/gorm" || strings.HasPrefix(importPath, "gorm.io/gorm/"):
		return layer(source) == "store" || layer(source) == "models"
	case strings.HasPrefix(importPath, "github.com/wailsapp/wails/"):
		return layer(source) == "handler" || source == "cmd"
	case strings.HasPrefix(importPath, "github.com/modelcontextprotocol/go-sdk/"):
		return source == "handler/mcp"
	case importPath == "github.com/coder/acp-go-sdk":
		return source == "external/acpclient"
	}
	target, isLocal := strings.CutPrefix(importPath, module+"internal/")
	if !isLocal && strings.HasPrefix(importPath, module+"api/") {
		target, isLocal = strings.TrimPrefix(importPath, module), true
	}
	if !isLocal {
		if importPath == module+"db" {
			return source == "store/sqlite" || source == "store/duckdb"
		}
		if importPath == module+"config" || importPath == module+"frontend" {
			return source == "cmd"
		}
		return !strings.HasPrefix(importPath, module)
	}
	if layer(target) == "pkg" {
		return true
	}
	switch layer(source) {
	case "pkg":
		return false
	case "cmd":
		return layer(target) != "cmd"
	case "handler":
		return layer(target) == "service" || layer(target) == "contracts" || layer(target) == "models" || layer(target) == "api"
	case "service":
		if layer(target) == "service" {
			return sharedByDomains(target) || domain(source) == domain(target) && serviceOrder(source) > serviceOrder(target)
		}
		return target == "store" || layer(target) == "contracts" || layer(target) == "models" || layer(target) == "api" ||
			layer(target) == "external"
	case "store":
		return target == "store" || layer(target) == "models" || layer(target) == "api"
	case "external":
		return layer(target) == "models" || layer(target) == "api" || target == "external/agent" ||
			(source == "external/acpclient" && target == "external/acpadapter")
	case "models":
		return layer(target) == "models"
	case "contracts":
		return layer(target) == "contracts" || layer(target) == "models" || layer(target) == "api" || layer(target) == "external"
	case "api":
		return layer(target) == "api" || layer(target) == "models" || layer(target) == "external"
	default:
		return false
	}
}

func serviceOrder(pkg string) int {
	switch pkg {
	case "service/execution/workflow":
		return 2
	case "service/collaboration/chat", "service/execution/runtime", "service/observability/tracer":
		return 1
	default:
		return 0
	}
}
