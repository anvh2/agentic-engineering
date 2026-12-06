// Package registry answers whether a downstream repository can resolve a Go
// module version, for delivery dependency gates. It reads: it never publishes a
// package, edits a go.mod, or changes a dependency version.
package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

// DefaultTimeout bounds one toolchain call (GO-15).
const DefaultTimeout = 2 * time.Minute

// notFound are the toolchain's own words for a version that does not exist.
// Any other failure, such as a network error, is not an answer.
var notFound = []string{"unknown revision", "no matching versions", "invalid version", "404 not found", "410 gone", "not found"}

// GoModules checks Go module versions.
type GoModules struct {
	// Timeout bounds one toolchain call; zero selects DefaultTimeout.
	Timeout time.Duration
}

// Available reports whether the downstream repository can resolve the version
// through its own module configuration. `go list -m` only reads.
func (g GoModules) Available(ctx context.Context, downstreamDir, module, version string) (bool, error) {
	timeout := g.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "list", "-m", "-json", module+"@"+version)
	cmd.Dir = downstreamDir
	cmd.Env = agent.CleanEnv(map[string]string{"GOWORK": "off", "GOFLAGS": "-mod=mod", "GOTOOLCHAIN": "local"})
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		message := strings.ToLower(stderr.String())
		for _, phrase := range notFound {
			if strings.Contains(message, phrase) {
				return false, nil
			}
		}
		return false, fmt.Errorf("resolve %s@%s: %w", module, version, err)
	}
	var found struct{ Version string }
	if err := json.Unmarshal(stdout.Bytes(), &found); err != nil {
		return false, fmt.Errorf("decode the module resolution of %s: %w", module, err)
	}
	return found.Version == version, nil
}
