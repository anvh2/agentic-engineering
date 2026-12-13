package doctor

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	doctorapi "github.com/anvh2/agentic-engineering/app/internal/service/team/doctor/api"
)

// Environment checks the current process environment without contacting providers
// or changing files. Git is probed with a bounded version command, and only in a
// build that may start native processes. dataDir and cacheDir are the
// application's configured locations, supplied by the composition root; an empty
// one is reported as not checked.
func Environment(ctx context.Context, dataDir, cacheDir string) []doctorapi.Check {
	checks := []doctorapi.Check{
		{Name: "Operating system", State: "DETECTED", Detail: runtime.GOOS + " / " + runtime.GOARCH},
	}
	home, err := os.UserHomeDir()
	if err != nil {
		checks = append(checks, doctorapi.Check{
			Name:   "User home",
			State:  "UNAVAILABLE",
			Detail: "Home directory could not be resolved",
			Action: "Check the desktop process environment",
		})
	} else if info, err := os.Stat(home); err != nil || !info.IsDir() {
		checks = append(checks, doctorapi.Check{
			Name:   "User home",
			State:  "UNAVAILABLE",
			Detail: "Home directory could not be inspected",
			Action: "Check directory access",
		})
	} else {
		checks = append(checks, doctorapi.Check{
			Name:   "User home",
			State:  "DETECTED",
			Detail: "Directory exists; write access not tested",
		})
	}
	for _, name := range []string{"git", "claude", "codex"} {
		if _, err := exec.LookPath(name); err != nil {
			checks = append(checks, doctorapi.Check{
				Name:   name,
				State:  "Not on PATH",
				Detail: "Not found on the desktop process PATH; other installations may exist",
				Action: "Check executable discovery or configure the harness path",
			})
		} else {
			checks = append(checks, doctorapi.Check{
				Name:   name,
				State:  "DETECTED",
				Detail: "Found on process PATH; execution and authentication not tested",
			})
		}
	}
	checks = append(checks, directoryCheck("Application storage", dataDir))
	checks = append(checks, directoryCheck("Application cache", cacheDir))
	knowledgeCache := ""
	if cacheDir != "" {
		knowledgeCache = filepath.Join(cacheDir, "knowledge")
	}
	checks = append(checks, directoryCheck("Knowledge cache", knowledgeCache))
	checks = append(checks, gitExecutionCheck(ctx))
	for _, name := range []string{"SQLite migrations", "DuckDB", "Knowledge import"} {
		checks = append(checks, doctorapi.Check{
			Name:   name,
			State:  "NOT_CHECKED",
			Detail: "Requires application-specific diagnostics",
		})
	}
	return checks
}

// directoryCheck does not create directories or claim that they are writable.
func directoryCheck(name, path string) doctorapi.Check {
	if path == "" {
		return doctorapi.Check{
			Name:   name,
			State:  "NOT_CHECKED",
			Detail: "Location was not supplied to the diagnostics",
		}
	}
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return doctorapi.Check{
			Name:   name,
			State:  "Not created",
			Detail: "Directory does not exist",
			Action: "Check first-run initialization and parent directory access",
		}
	}
	if err != nil {
		return doctorapi.Check{
			Name:   name,
			State:  "UNAVAILABLE",
			Detail: "Directory could not be inspected",
			Action: "Check filesystem permissions",
		}
	}
	if !info.IsDir() {
		return doctorapi.Check{
			Name:   name,
			State:  "Invalid",
			Detail: "Configured location is not a directory",
			Action: "Correct the configured location",
		}
	}
	return doctorapi.Check{Name: name, State: "DETECTED", Detail: "Directory exists; write access not tested"}
}

// gitExecutionCheck distinguishes an executable on PATH from a working Git
// installation. Output is discarded to avoid leaking local diagnostics. A build
// that may not start native processes reports the probe as not checked.
func gitExecutionCheck(ctx context.Context) doctorapi.Check {
	if err := agent.NativeLaunchAllowed(); err != nil {
		return doctorapi.Check{
			Name:   "Git execution",
			State:  "NOT_CHECKED",
			Detail: "This build does not start native processes",
		}
	}
	path, err := exec.LookPath("git")
	if err != nil {
		return doctorapi.Check{
			Name:   "Git execution",
			State:  "UNAVAILABLE",
			Detail: "Git is not on the desktop process PATH",
			Action: "Install Git or correct the desktop PATH",
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Run(); err != nil {
		return doctorapi.Check{
			Name:   "Git execution",
			State:  "FAILED",
			Detail: "Git version probe failed or timed out",
			Action: "Verify git --version in a terminal and check Command Line Tools on macOS",
		}
	}
	return doctorapi.Check{
		Name:   "Git execution",
		State:  "PASSED",
		Detail: "Git version command completed; remote access not tested",
	}
}
