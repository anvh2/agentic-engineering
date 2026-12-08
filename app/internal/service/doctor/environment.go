package doctor

import (
	"os"
	"os/exec"
	"runtime"
)

// Check describes an observed condition, not an inferred application health status.
type Check struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Detail string `json:"detail"`
	Action string `json:"action"`
}

// Environment checks the current process environment without starting external
// programs, contacting providers, or changing files.
func Environment() []Check {
	checks := []Check{
		{Name: "Operating system", State: "Detected", Detail: runtime.GOOS + " / " + runtime.GOARCH},
	}
	home, err := os.UserHomeDir()
	if err != nil {
		checks = append(checks, Check{Name: "User home", State: "Unavailable", Detail: "Home directory could not be resolved", Action: "Check the desktop process environment"})
	} else if info, err := os.Stat(home); err != nil || !info.IsDir() {
		checks = append(checks, Check{Name: "User home", State: "Unavailable", Detail: "Home directory could not be inspected", Action: "Check directory access"})
	} else {
		checks = append(checks, Check{Name: "User home", State: "Detected", Detail: "Directory exists; write access not tested"})
	}
	for _, name := range []string{"git", "claude", "codex"} {
		if _, err := exec.LookPath(name); err != nil {
			checks = append(checks, Check{Name: name, State: "Not on PATH", Detail: "Not found on the desktop process PATH; other installations may exist", Action: "Check executable discovery or configure the harness path"})
		} else {
			checks = append(checks, Check{Name: name, State: "Detected", Detail: "Found on process PATH; execution and authentication not tested"})
		}
	}
	for _, name := range []string{"Application storage", "SQLite migrations", "DuckDB", "Knowledge import"} {
		checks = append(checks, Check{Name: name, State: "Not checked", Detail: "Requires application-specific diagnostics"})
	}
	return checks
}
