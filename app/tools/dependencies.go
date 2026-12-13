// Package tools holds the checks that validate the repository itself.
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

// dependencyViolations lists the imports under root/dirs that cross a production
// layer boundary. It reads source files, so build-tagged files are covered too.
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

// layer names the production layer of a package. A module's persisted models
// live in its model package and its contracts in its api package.
func layer(pkg string) string {
	if strings.HasPrefix(pkg, "service/") {
		if strings.HasSuffix(pkg, "/model") {
			return "models"
		}
		if strings.HasSuffix(pkg, "/api") {
			return "api"
		}
	}
	level, _, _ := strings.Cut(pkg, "/")
	return level
}

// domain names the domain that owns a service package.
func domain(pkg string) string {
	owner, _, _ := strings.Cut(strings.TrimPrefix(pkg, "service/"), "/")
	return owner
}

// sharedByDomains are the observability implementations every domain may call:
// trace instrumentation and the pure budget policy.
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
		// Persisted models carry their generated query sets.
		return layer(source) == "store" || layer(source) == "models"
	case strings.HasPrefix(importPath, "github.com/wailsapp/wails/"):
		return layer(source) == "handler" || source == "cmd"
	case strings.HasPrefix(importPath, "github.com/modelcontextprotocol/go-sdk/"):
		return source == "handler/mcp"
	case importPath == "github.com/coder/acp-go-sdk":
		return source == "external/acpclient"
	}
	target, isLocal := strings.CutPrefix(importPath, module+"internal/")
	if !isLocal {
		if importPath == module+"db" {
			return source == "store/sqlite" || source == "store/duckdb"
		}
		if importPath == module+"config" || importPath == module+"frontend" {
			return source == "cmd"
		}
		return !strings.HasPrefix(importPath, module)
	}
	// Utilities carry no domain logic: every layer may use them, and they use only each other.
	if layer(target) == "pkg" {
		return true
	}
	switch layer(source) {
	case "pkg":
		return false
	case "cmd":
		return layer(target) != "cmd"
	case "handler":
		return layer(target) == "service" || layer(target) == "models" || layer(target) == "api"
	case "service":
		if layer(target) == "service" {
			// Another domain is reached through its api and model packages.
			return sharedByDomains(target) || domain(source) == domain(target) && serviceOrder(source) > serviceOrder(target)
		}
		return target == "store" || layer(target) == "models" || layer(target) == "api" || layer(target) == "external"
	case "store":
		return target == "store" || layer(target) == "models" || layer(target) == "api"
	case "external":
		// The ACP client launches the application-managed adapters.
		return layer(target) == "models" || layer(target) == "api" || target == "external/agent" ||
			(source == "external/acpclient" && target == "external/acpadapter")
	case "models":
		return layer(target) == "models"
	case "api":
		// Contracts may carry persisted models and native harness types.
		return layer(target) == "api" || layer(target) == "models" || layer(target) == "external"
	default:
		return false
	}
}

// serviceOrder ranks the packages of one domain, so they cannot form a cycle.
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
