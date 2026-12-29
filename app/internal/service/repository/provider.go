package repository

import "regexp"

// Operation is one navigation question.
type Operation string

const (
	Definition      Operation = "definition"
	References      Operation = "references"
	Implementations Operation = "implementations"
	Symbols         Operation = "symbols"
	SymbolSearch    Operation = "symbol-search"
)

// Command is how a provider answers one operation.
type Command struct {
	// Args are the arguments; {file}, {line}, {column} and {query} are replaced.
	Args []string
	// Line matches an output line that names a location, with the groups path,
	// line, column, end_line, end_column, name, kind and indent. A command
	// without a path group answers about the file it was given.
	Line *regexp.Regexp
	// FirstOnly takes the first matching line only: what follows is prose.
	FirstOnly bool
}

// Provider describes one language tool as data.
type Provider struct {
	Language   string
	Marker     string
	Extensions []string
	Executable string
	// Env names the caller's variables the tool may see besides the base
	// environment. Antra's own credentials are never among them.
	Env []string
	// Set are the variables Antra sets for the tool.
	Set map[string]string
	// CacheFailure matches what the tool prints when it cannot write its build
	// cache.
	CacheFailure *regexp.Regexp
	Commands     map[Operation]Command
}

const goplsLocation = `^(?P<path>.+?):(?P<line>\d+):(?P<column>\d+)(?:-(?:(?P<end_line>\d+):)?(?P<end_column>\d+))?`

// Providers is the registry of navigation providers.
func Providers() []Provider {
	locations := regexp.MustCompile(goplsLocation + `$`)
	return []Provider{
		{
			Language:   "Go",
			Marker:     "go.mod",
			Extensions: []string{".go"},
			Executable: "gopls",
			Env: []string{
				"GOCACHE", "GOPATH", "GOMODCACHE", "GOFLAGS", "GOWORK", "GOTOOLCHAIN", "GOPROXY", "GOPRIVATE",
				"GONOPROXY", "GONOSUMDB", "GOSUMDB", "GOENV", "GOROOT", "GOOS", "GOARCH", "CGO_ENABLED", "GOTMPDIR",
				"GOPLSCACHE", "XDG_CACHE_HOME", "XDG_CONFIG_HOME",
				// Version managers put go behind a shim that reads these.
				"ASDF_DIR", "ASDF_DATA_DIR", "ASDF_GOLANG_VERSION", "MISE_DATA_DIR",
			},
			// gopls and go start a telemetry process of their own session,
			// which would outlive the command; this value tells them not to.
			Set:          map[string]string{"GO_TELEMETRY_CHILD": "2"},
			CacheFailure: regexp.MustCompile(`failed to initialize build cache|build cache is required|GOCACHE is not defined|go-build[^\n]*(operation not permitted|permission denied|read-only file system)`),
			Commands: map[Operation]Command{
				Definition: {
					Args:      []string{"definition", "{file}:{line}:{column}"},
					Line:      regexp.MustCompile(goplsLocation + `: defined here as `),
					FirstOnly: true,
				},
				References: {
					Args: []string{"references", "{file}:{line}:{column}"},
					Line: locations,
				},
				Implementations: {
					Args: []string{"implementation", "{file}:{line}:{column}"},
					Line: locations,
				},
				Symbols: {
					Args: []string{"symbols", "{file}"},
					Line: regexp.MustCompile(`^(?P<indent>\t*)(?P<name>.+) (?P<kind>[A-Za-z]+) (?P<line>\d+):(?P<column>\d+)-(?P<end_line>\d+):(?P<end_column>\d+)$`),
				},
				SymbolSearch: {
					Args: []string{"workspace_symbol", "{query}"},
					Line: regexp.MustCompile(goplsLocation + ` (?P<name>.+) (?P<kind>[A-Za-z]+)$`),
				},
			},
		},
	}
}
