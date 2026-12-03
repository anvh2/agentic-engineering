package issues

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/version"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

// environmentCheck performs bounded, no-inference probes. It never executes
// repository scripts or installs dependencies. Unknown version expressions fail
// explicitly instead of silently declaring compatibility.
func environmentCheck(ctx context.Context, directory, searchPath string, timeout time.Duration) error {
	for _, relative := range markerDirectories {
		base := filepath.Join(directory, relative)
		for _, marker := range toolMarkers {
			if _, err := os.Stat(filepath.Join(base, marker.file)); err == nil && !onPath(marker.tool, searchPath) {
				return fmt.Errorf("preflight: required executable %s is unavailable", marker.tool)
			}
		}
		raw, err := os.ReadFile(filepath.Join(base, "go.mod"))
		if err == nil {
			match := goDirective.FindStringSubmatch(string(raw))
			output, err := probeVersion(ctx, base, searchPath, timeout, "go", "version")
			if err != nil {
				return err
			}
			fields := strings.Fields(output)
			if len(fields) < 3 || !version.IsValid(fields[2]) {
				return errors.New("preflight: unrecognized Go version")
			}
			if len(match) > 1 && version.Compare(fields[2], "go"+match[1]) < 0 {
				return fmt.Errorf("preflight: Go %s required, found %s", match[1], fields[2])
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("read go.mod: %w", err)
		}
		raw, err = os.ReadFile(filepath.Join(base, "package.json"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read package.json: %w", err)
		}
		var pkg struct {
			Engines         map[string]string          `json:"engines"`
			Scripts         map[string]string          `json:"scripts"`
			Dependencies    map[string]json.RawMessage `json:"dependencies"`
			DevDependencies map[string]json.RawMessage `json:"devDependencies"`
		}
		if err := json.Unmarshal(raw, &pkg); err != nil {
			return fmt.Errorf("parse package.json: %w", err)
		}
		output, err := probeVersion(ctx, base, searchPath, timeout, "node", "--version")
		if err != nil {
			return err
		}
		major, err := strconv.Atoi(strings.Split(strings.TrimPrefix(strings.TrimSpace(output), "v"), ".")[0])
		if err != nil {
			return errors.New("preflight: unrecognized Node version")
		}
		for _, script := range pkg.Scripts {
			if strings.Contains(script, "--experimental-strip-types") && major < 22 {
				return errors.New("preflight: --experimental-strip-types requires Node >=22")
			}
		}
		for _, filename := range []string{".node-version", ".nvmrc"} {
			versionFile, readErr := os.ReadFile(filepath.Join(base, filename))
			if readErr == nil {
				if err := checkNodeEngine(strings.TrimSpace(output), strings.TrimSpace(string(versionFile))); err != nil {
					return err
				}
			} else if !errors.Is(readErr, os.ErrNotExist) {
				return fmt.Errorf("read Node version requirement: %w", readErr)
			}
		}
		if expression := pkg.Engines["node"]; expression != "" {
			if err := checkNodeEngine(strings.TrimSpace(output), expression); err != nil {
				return err
			}
		}
		if !onPath("npm", searchPath) {
			return errors.New("preflight: npm is unavailable")
		}
		if len(pkg.Dependencies)+len(pkg.DevDependencies) > 0 {
			if !dependenciesInstalled(base) {
				return errors.New("preflight: install repository dependencies before native execution")
			}
		}
	}
	// Probe only an owned temporary file, never shared cache contents.
	cacheProbe, err := os.CreateTemp(os.TempDir(), "ae-cache-preflight-*")
	if err != nil {
		return fmt.Errorf("preflight: temporary cache root is not writable: %w", err)
	}
	cacheName := cacheProbe.Name()
	if err := errors.Join(cacheProbe.Close(), os.Remove(cacheName)); err != nil {
		return err
	}
	// Prove workspace writes without changing tracked files. Remove only our probe.
	probe, err := os.CreateTemp(directory, ".ae-preflight-*")
	if err != nil {
		return fmt.Errorf("preflight: workspace is not writable: %w", err)
	}
	name := probe.Name()
	return errors.Join(probe.Close(), os.Remove(name))
}

var goDirective = regexp.MustCompile(`(?m)^go\s+([0-9.]+)`)
var nodeConstraint = regexp.MustCompile(`^(>=|>|<=|<|\^|~|=)?\s*v?(\d+)(?:\.(\d+|x|\*))?(?:\.(\d+|x|\*))?$`)

func checkNodeEngine(actual, requirement string) error {
	// Common npm engine expressions; unsupported syntax is visible and blocks.
	for _, alternative := range strings.Split(requirement, "||") {
		valid := true
		for _, clause := range strings.Fields(strings.TrimSpace(alternative)) {
			m := nodeConstraint.FindStringSubmatch(clause)
			if m == nil {
				valid = false
				break
			}
			min := "go" + m[2] + ".0.0"
			if m[3] != "" && m[3] != "x" && m[3] != "*" {
				min = "go" + m[2] + "." + m[3] + ".0"
			}
			if m[4] != "" && m[4] != "x" && m[4] != "*" {
				min = "go" + m[2] + "." + m[3] + "." + m[4]
			}
			current := "go" + strings.TrimPrefix(actual, "v")
			cmp := version.Compare(current, min)
			major, _ := strconv.Atoi(m[2])
			switch m[1] {
			case ">=":
				valid = valid && cmp >= 0
			case ">":
				valid = valid && cmp > 0
			case "<=":
				valid = valid && cmp <= 0
			case "<":
				valid = valid && cmp < 0
			case "^":
				valid = valid && cmp >= 0 && version.Compare(current, fmt.Sprintf("go%d.0.0", major+1)) < 0
			case "~":
				valid = valid && cmp >= 0 && strings.HasPrefix(current, "go"+m[2]+"."+m[3]+".")
			default:
				if m[3] == "" || m[3] == "x" || m[3] == "*" {
					valid = valid && strings.HasPrefix(current, "go"+m[2]+".")
				} else if m[4] == "" || m[4] == "x" || m[4] == "*" {
					valid = valid && strings.HasPrefix(current, "go"+m[2]+"."+m[3]+".")
				} else {
					valid = valid && cmp == 0
				}
			}
		}
		if valid && strings.TrimSpace(alternative) != "" {
			return nil
		}
	}
	return fmt.Errorf("preflight: Node %s does not satisfy supported engine constraint %q", actual, requirement)
}

func probeVersion(ctx context.Context, directory, searchPath string, timeout time.Duration, tool string, args ...string) (string, error) {
	var binary string
	for _, dir := range filepath.SplitList(searchPath) {
		path, err := exec.LookPath(filepath.Join(dir, tool))
		if err == nil {
			binary = path
			break
		}
	}
	if binary == "" {
		return "", fmt.Errorf("preflight: %s is unavailable", tool)
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, binary, args...)
	cmd.Dir = directory
	cmd.Env = agent.CleanEnv(map[string]string{"PATH": searchPath, "GOTOOLCHAIN": "local"})
	var output boundedProbeOutput
	cmd.Stdout = &output
	cmd.Stderr = &output
	err := cmd.Run()
	if err != nil {
		return "", fmt.Errorf("preflight: %s version probe failed: %w", tool, err)
	}
	if output.overflow {
		return "", errors.New("preflight: version output exceeded limit")
	}
	return output.String(), nil
}

// boundedProbeOutput drains excess output without retaining it.
type boundedProbeOutput struct {
	bytes.Buffer
	overflow bool
}

func (b *boundedProbeOutput) Write(p []byte) (int, error) {
	n := len(p)
	remaining := 4096 - b.Len()
	if n > remaining {
		b.overflow = true
		p = p[:remaining]
	}
	_, err := b.Buffer.Write(p)
	return n, err
}

// dependenciesInstalled reports whether node_modules exists in dir or in one of
// its parents, which is where Node and npm resolve packages from. An isolated
// worktree lives inside its repository, so the repository's install is found
// from there; a fresh worktree never holds its own copy because node_modules is
// not tracked.
func dependenciesInstalled(dir string) bool {
	for current := filepath.Clean(dir); ; {
		if info, err := os.Stat(filepath.Join(current, "node_modules")); err == nil && info.IsDir() {
			return true
		}
		parent := filepath.Dir(current)
		if parent == current {
			return false
		}
		current = parent
	}
}
