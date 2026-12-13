package environment

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/version"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
)

// Check performs bounded, no-inference probes. It never executes
// repository scripts, installs dependencies or downloads toolchains. Every
// manifest found in the checkout is checked, so nested modules and monorepos
// are covered. A requirement that is not met returns a *PreflightError;
// conditions that only make some work harder (a fresh worktree without
// node_modules) are reported by Warnings instead.
func Check(ctx context.Context, directory, searchPath string, timeout time.Duration) error {
	roots := []string{directory}
	worktree, err := os.OpenRoot(directory)
	if err != nil {
		return runtimeapi.NewPreflightError(roots, runtimeapi.CodeWorkspaceNotWritten, "workspace.readable", "a readable worktree", "",
			"the worktree cannot be opened: "+err.Error(), "Check that the worktree exists and is readable, then retry.")
	}
	defer func() { _ = worktree.Close() }() // Read only: nothing is lost when closing fails.
	for _, relative := range manifestDirectories(directory) {
		base := filepath.Join(directory, relative)
		manifest := filepath.ToSlash(relative)
		for _, marker := range toolMarkers {
			if _, err := os.Stat(filepath.Join(base, marker.file)); err == nil && !onPath(marker.tool, searchPath) {
				return runtimeapi.NewPreflightError(roots, runtimeapi.CodeToolMissing, "executable."+marker.tool,
					"executable "+marker.tool+" on the agent PATH", manifest,
					marker.tool+" is required by "+filepath.ToSlash(filepath.Join(relative, marker.file))+" but is not on the agent PATH ("+searchPath+")",
					"Install "+marker.tool+" or add its directory to the PATH the application starts with (a desktop app does not read shell profiles), then retry.")
			}
		}
		if err := checkGoModule(ctx, roots, worktree, base, manifest, searchPath, timeout); err != nil {
			return err
		}
		if err := checkNodePackage(ctx, roots, worktree, base, manifest, searchPath, timeout); err != nil {
			return err
		}
	}
	// Probe only an owned temporary file, never shared cache contents.
	cacheProbe, err := os.CreateTemp(os.TempDir(), "ae-cache-preflight-*")
	if err != nil {
		return runtimeapi.NewPreflightError(roots, runtimeapi.CodeWorkspaceNotWritten, "cache.writable", "a writable temporary directory", "",
			"the temporary cache root is not writable: "+err.Error(), "Free space or fix permissions on the system temporary directory, then retry.")
	}
	cacheName := cacheProbe.Name()
	if err := errors.Join(cacheProbe.Close(), os.Remove(cacheName)); err != nil {
		return err
	}
	// Prove workspace writes without changing tracked files. Remove only our probe.
	probe, err := os.CreateTemp(directory, ".ae-preflight-*")
	if err != nil {
		return runtimeapi.NewPreflightError(roots, runtimeapi.CodeWorkspaceNotWritten, "workspace.writable", "a writable worktree", "",
			"the worktree is not writable: "+err.Error(), "Fix the permissions or free the disk space of the worktree, then retry.")
	}
	name := probe.Name()
	return errors.Join(probe.Close(), os.Remove(name))
}

// maxManifestBytes is far above any real manifest.
const maxManifestBytes = 4 << 20

// readManifest reads a manifest of a worktree. The repository decides what is
// at that path, so a link may not lead out of the worktree, and a pipe, a device
// or an endless file must not block or exhaust the application.
func readManifest(worktree *os.Root, name string) ([]byte, error) {
	// Without O_NONBLOCK, opening a pipe waits for a writer.
	file, err := worktree.OpenFile(filepath.FromSlash(name), os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }() // Read only: nothing is lost when closing fails.
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("it is not a regular file")
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxManifestBytes+1))
	if err == nil && len(raw) > maxManifestBytes {
		return nil, fmt.Errorf("it is larger than %d bytes", maxManifestBytes)
	}
	return raw, err
}

// localGoVersion names the Go on PATH without any toolchain selection.
func localGoVersion(ctx context.Context, base, searchPath string, timeout time.Duration) string {
	local, _ := probeVersion(ctx, base, searchPath, timeout, map[string]string{"GOTOOLCHAIN": "local", "GOPROXY": "off"}, "go", "version")
	if fields := strings.Fields(local); len(fields) >= 3 {
		return "Go " + strings.TrimPrefix(fields[2], "go")
	}
	return "an unrecognized Go"
}

// goProbeFailure explains a failed "go version" in a module: a required
// toolchain that is not cached, or a broken Go.
func goProbeFailure(roots []string, requirement, manifest, required, found string, probeErr error) error {
	code, detail, remediation := runtimeapi.CodeProbeFailed, "go version failed in the module: "+probeErr.Error(), "Run `go version` in the repository to see the error, then retry."
	if required != "" {
		code = runtimeapi.CodeGoToolchainMissing
		detail = "go.mod requires Go " + required + "; the PATH provides " + found + " and no cached go" + required +
			" toolchain could be selected (downloads are disabled during preflight). " + probeErr.Error()
		remediation = "Cache the toolchain once with `GOTOOLCHAIN=go" + required + " go version` in the repository, or install Go " +
			required + " or newer on the PATH, then retry."
	}
	return runtimeapi.NewPreflightError(roots, code, "go.toolchain", requirement, manifest, detail, remediation)
}

// checkGoModule verifies the Go toolchain the agent would actually get in the
// module. It does not force GOTOOLCHAIN=local: Go's own selection decides, so
// an already cached toolchain for the go.mod version counts. Downloads are
// switched off (GOPROXY=off), so a toolchain that is not cached is reported
// instead of fetched.
func checkGoModule(ctx context.Context, roots []string, worktree *os.Root, base, manifest, searchPath string, timeout time.Duration) error {
	raw, err := readManifest(worktree, path.Join(manifest, "go.mod"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return runtimeapi.NewPreflightError(roots, runtimeapi.CodeManifestUnreadable, "manifest.go", "a readable go.mod", manifest,
			"go.mod cannot be read: "+err.Error(), "Make go.mod a readable regular file inside the repository, then retry.")
	}
	required := ""
	if match := goDirective.FindStringSubmatch(string(raw)); len(match) > 1 && version.IsValid("go"+match[1]) {
		required = match[1]
	}
	requirement := "a working Go toolchain"
	if required != "" {
		requirement = "Go >= " + required
	}
	output, probeErr := probeVersion(ctx, base, searchPath, timeout, map[string]string{"GOPROXY": "off"}, "go", "version")
	if probeErr != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if probeErr != nil {
		found := localGoVersion(ctx, base, searchPath, timeout)
		return goProbeFailure(roots, requirement, manifest, required, found, probeErr)
	}
	fields := strings.Fields(output)
	if len(fields) < 3 || !version.IsValid(fields[2]) {
		return runtimeapi.NewPreflightError(roots, runtimeapi.CodeProbeFailed, "go.version", requirement, manifest,
			"the Go version output was not recognized: "+output, "Run `go version` in the repository to see what it prints, then retry.")
	}
	if required != "" && version.Compare(fields[2], "go"+required) < 0 {
		return runtimeapi.NewPreflightError(roots, runtimeapi.CodeGoVersion, "go.version", requirement, manifest,
			"Go "+strings.TrimPrefix(fields[2], "go")+" is selected for this module but go.mod requires "+required,
			"Allow automatic toolchain selection (unset GOTOOLCHAIN=local) or install Go "+required+" or newer, then retry.")
	}
	return nil
}

// checkNodePackage verifies the Node requirements a package.json declares. A
// missing node_modules is not a failure: a fresh worktree never has one and
// the agent can install dependencies itself.
func checkNodePackage(ctx context.Context, roots []string, worktree *os.Root, base, manifest, searchPath string, timeout time.Duration) error {
	raw, err := readManifest(worktree, path.Join(manifest, "package.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return runtimeapi.NewPreflightError(roots, runtimeapi.CodeManifestUnreadable, "manifest.node", "a readable package.json", manifest,
			"package.json cannot be read: "+err.Error(), "Make package.json a readable regular file inside the repository, then retry.")
	}
	var pkg struct {
		Engines map[string]string `json:"engines"`
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal(raw, &pkg); err != nil {
		return runtimeapi.NewPreflightError(roots, runtimeapi.CodeManifestUnreadable, "manifest.node", "a valid package.json", manifest,
			"package.json is not valid JSON: "+err.Error(), "Fix package.json, then retry.")
	}
	output, err := probeVersion(ctx, base, searchPath, timeout, nil, "node", "--version")
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return runtimeapi.NewPreflightError(roots, runtimeapi.CodeProbeFailed, "node.version", "a working Node.js", manifest,
			err.Error(), "Run `node --version` in the repository to see the error, then retry.")
	}
	actual := strings.TrimSpace(output)
	major, err := strconv.Atoi(strings.Split(strings.TrimPrefix(actual, "v"), ".")[0])
	if err != nil {
		return runtimeapi.NewPreflightError(roots, runtimeapi.CodeNodeVersion, "node.version", "a recognizable Node.js version", manifest,
			"node --version printed "+actual, "Run `node --version` in the repository to see what it prints, then retry.")
	}
	unmet := func(requirement string) error {
		return runtimeapi.NewPreflightError(roots, runtimeapi.CodeNodeVersion, "node.version", "Node.js "+requirement, manifest,
			"Node "+actual+" does not satisfy "+requirement,
			"Install a Node.js version that satisfies "+requirement+" and put it on the PATH the application starts with, then retry.")
	}
	for _, script := range pkg.Scripts {
		if strings.Contains(script, "--experimental-strip-types") && major < 22 {
			return unmet(">=22 (--experimental-strip-types)")
		}
	}
	for _, filename := range []string{".node-version", ".nvmrc"} {
		versionFile, readErr := readManifest(worktree, path.Join(manifest, filename))
		if readErr == nil {
			if err := checkNodeEngine(actual, strings.TrimSpace(string(versionFile))); err != nil {
				return unmet(strings.TrimSpace(string(versionFile)) + " (" + filename + ")")
			}
		} else if !errors.Is(readErr, os.ErrNotExist) {
			return runtimeapi.NewPreflightError(roots, runtimeapi.CodeManifestUnreadable, "manifest.node", "a readable "+filename, manifest,
				filename+" cannot be read: "+readErr.Error(), "Make it a readable regular file inside the repository, then retry.")
		}
	}
	if expression := pkg.Engines["node"]; expression != "" {
		if err := checkNodeEngine(actual, expression); err != nil {
			return unmet(expression + " (engines.node)")
		}
	}
	return nil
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

// probeVersion runs one version probe in the agent's environment and returns
// its bounded output, which is kept on failure so the diagnostic can show it.
// extra overrides single variables of that environment.
func probeVersion(ctx context.Context, directory, searchPath string, timeout time.Duration, extra map[string]string, tool string, args ...string) (string, error) {
	var binary string
	for _, dir := range filepath.SplitList(searchPath) {
		resolved, err := exec.LookPath(filepath.Join(dir, tool))
		if err == nil {
			binary = resolved
			break
		}
	}
	if binary == "" {
		return "", fmt.Errorf("%s is unavailable", tool)
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, binary, args...)
	cmd.Dir = directory
	env := map[string]string{"PATH": searchPath}
	for k, v := range extra {
		env[k] = v
	}
	cmd.Env = agent.CleanEnv(env)
	var output boundedProbeOutput
	cmd.Stdout = &output
	cmd.Stderr = &output
	err := cmd.Run()
	if output.overflow {
		return "", errors.New("version output exceeded limit")
	}
	if err != nil && ctx.Err() != nil {
		return output.String(), ctx.Err()
	}
	if err != nil {
		return output.String(), fmt.Errorf("%s %s failed: %w: %s", tool, strings.Join(args, " "), err, strings.TrimSpace(output.String()))
	}
	return output.String(), nil
}

// boundedProbeOutput drains excess output without retaining it.
// It does not embed bytes.Buffer: the promoted ReadFrom would let io.Copy
// bypass Write and ignore the limit.
type boundedProbeOutput struct {
	buf      bytes.Buffer
	overflow bool
}

func (b *boundedProbeOutput) String() string { return b.buf.String() }

func (b *boundedProbeOutput) Write(p []byte) (int, error) {
	n := len(p)
	remaining := 4096 - b.buf.Len()
	if n > remaining {
		b.overflow = true
		p = p[:max(remaining, 0)]
	}
	_, err := b.buf.Write(p)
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
