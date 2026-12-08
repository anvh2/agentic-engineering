package doctor

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/anvh2/agentic-engineering/app/config"
)

// Check describes an observed condition, not an inferred application health status.
type Check struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Detail string `json:"detail"`
	Action string `json:"action"`
}

// Environment checks the current process environment without contacting providers
// or changing files. Git is probed with a bounded version command.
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
	cfg, err := config.Load()
	if err != nil {
		checks = append(checks, Check{Name: "Application configuration", State: "Invalid", Detail: "Application configuration could not be loaded", Action: "Correct the desktop configuration and restart"})
	} else {
		checks = append(checks, directoryCheck("Application storage", cfg.DataDir))
		checks = append(checks, directoryCheck("Application cache", cfg.CacheDir))
		checks = append(checks, directoryCheck("Knowledge cache", filepath.Join(cfg.CacheDir, "knowledge")))
	}
	checks = append(checks, gitExecutionCheck())
	for _, name := range []string{"SQLite migrations", "DuckDB", "Knowledge import"} {
		checks = append(checks, Check{Name: name, State: "Not checked", Detail: "Requires application-specific diagnostics"})
	}
	return checks
}

// directoryCheck does not create directories or claim that they are writable.
func directoryCheck(name, path string) Check {
	info, err := os.Stat(path)
	switch {
	case os.IsNotExist(err):
		return Check{Name: name, State: "Not created", Detail: "Directory does not exist", Action: "Check first-run initialization and parent directory access"}
	case err != nil:
		return Check{Name: name, State: "Unavailable", Detail: "Directory could not be inspected", Action: "Check filesystem permissions"}
	case !info.IsDir():
		return Check{Name: name, State: "Invalid", Detail: "Configured location is not a directory", Action: "Correct the configured location"}
	default:
		return Check{Name: name, State: "Detected", Detail: "Directory exists; write access not tested"}
	}
}

// gitExecutionCheck distinguishes an executable on PATH from a working Git
// installation. Output is discarded to avoid leaking local diagnostics.
func gitExecutionCheck() Check {
	path, err := exec.LookPath("git")
	if err != nil {
		return Check{Name: "Git execution", State: "Unavailable", Detail: "Git is not on the desktop process PATH", Action: "Install Git or correct the desktop PATH"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Run(); err != nil {
		return Check{Name: "Git execution", State: "Failed", Detail: "Git version probe failed or timed out", Action: "Verify git --version in a terminal and check Command Line Tools on macOS"}
	}
	return Check{Name: "Git execution", State: "Passed", Detail: "Git version command completed; remote access not tested"}
}
