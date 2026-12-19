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
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
)

func Check(ctx context.Context, directory, searchPath string, timeout time.Duration) error {
	roots := []string{directory}
	worktree, err := os.OpenRoot(directory)
	if err != nil {
		return exemodels.NewPreflightError(roots, exemodels.CodeWorkspaceNotWritten, "workspace.readable", "a readable worktree", "",
			"the worktree cannot be opened: "+err.Error(), "Check that the worktree exists and is readable, then retry.")
	}
	defer func() { _ = worktree.Close() }()
	directories := manifestDirectories(directory)
	rootManifest := len(directories) > 0 && directories[0] == "."
	for _, relative := range directories {
		if rootManifest && relative != "." {
			// The root manifest is the project the issue builds; nested
			// sub-projects (examples, fixtures, tools) only warn, through Warnings.
			continue
		}
		base := filepath.Join(directory, relative)
		manifest := filepath.ToSlash(relative)
		for _, marker := range toolMarkers {
			if _, err := os.Stat(filepath.Join(base, marker.file)); err == nil && !onPath(marker.tool, searchPath) {
				return exemodels.NewPreflightError(roots, exemodels.CodeToolMissing, "executable."+marker.tool,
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
	cacheProbe, err := os.CreateTemp(os.TempDir(), "ae-cache-preflight-*")
	if err != nil {
		return exemodels.NewPreflightError(roots, exemodels.CodeWorkspaceNotWritten, "cache.writable", "a writable temporary directory", "",
			"the temporary cache root is not writable: "+err.Error(), "Free space or fix permissions on the system temporary directory, then retry.")
	}
	cacheName := cacheProbe.Name()
	if err := errors.Join(cacheProbe.Close(), os.Remove(cacheName)); err != nil {
		return err
	}
	probe, err := os.CreateTemp(directory, ".ae-preflight-*")
	if err != nil {
		return exemodels.NewPreflightError(roots, exemodels.CodeWorkspaceNotWritten, "workspace.writable", "a writable worktree", "",
			"the worktree is not writable: "+err.Error(), "Fix the permissions or free the disk space of the worktree, then retry.")
	}
	name := probe.Name()
	return errors.Join(probe.Close(), os.Remove(name))
}

const maxManifestBytes = 4 << 20

func readManifest(worktree *os.Root, name string) ([]byte, error) {
	file, err := worktree.OpenFile(filepath.FromSlash(name), os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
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

func localGoVersion(ctx context.Context, base, searchPath string, timeout time.Duration) string {
	local, _ := probeVersion(ctx, base, searchPath, timeout, map[string]string{"GOTOOLCHAIN": "local", "GOPROXY": "off"}, "go", "version")
	if fields := strings.Fields(local); len(fields) >= 3 {
		return "Go " + strings.TrimPrefix(fields[2], "go")
	}
	return "an unrecognized Go"
}

func goProbeFailure(roots []string, requirement, manifest, required, found string, probeErr error) error {
	code, detail, remediation := exemodels.CodeProbeFailed, "go version failed in the module: "+probeErr.Error(), "Run `go version` in the repository to see the error, then retry."
	if required != "" {
		code = exemodels.CodeGoToolchainMissing
		detail = "go.mod requires Go " + required + "; the PATH provides " + found + " and no cached go" + required +
			" toolchain could be selected (downloads are disabled during preflight). " + probeErr.Error()
		remediation = "Cache the toolchain once with `GOTOOLCHAIN=go" + required + " go version` in the repository, or install Go " +
			required + " or newer on the PATH, then retry."
	}
	return exemodels.NewPreflightError(roots, code, "go.toolchain", requirement, manifest, detail, remediation)
}

func checkGoModule(ctx context.Context, roots []string, worktree *os.Root, base, manifest, searchPath string, timeout time.Duration) error {
	raw, err := readManifest(worktree, path.Join(manifest, "go.mod"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return exemodels.NewPreflightError(roots, exemodels.CodeManifestUnreadable, "manifest.go", "a readable go.mod", manifest,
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
		return exemodels.NewPreflightError(roots, exemodels.CodeProbeFailed, "go.version", requirement, manifest,
			"the Go version output was not recognized: "+output, "Run `go version` in the repository to see what it prints, then retry.")
	}
	if required != "" && version.Compare(fields[2], "go"+required) < 0 {
		return exemodels.NewPreflightError(roots, exemodels.CodeGoVersion, "go.version", requirement, manifest,
			"Go "+strings.TrimPrefix(fields[2], "go")+" is selected for this module but go.mod requires "+required,
			"Allow automatic toolchain selection (unset GOTOOLCHAIN=local) or install Go "+required+" or newer, then retry.")
	}
	return nil
}

func checkNodePackage(ctx context.Context, roots []string, worktree *os.Root, base, manifest, searchPath string, timeout time.Duration) error {
	raw, err := readManifest(worktree, path.Join(manifest, "package.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return exemodels.NewPreflightError(roots, exemodels.CodeManifestUnreadable, "manifest.node", "a readable package.json", manifest,
			"package.json cannot be read: "+err.Error(), "Make package.json a readable regular file inside the repository, then retry.")
	}
	var pkg struct {
		Engines map[string]string `json:"engines"`
		Scripts map[string]string `json:"scripts"`
	}
	if err := json.Unmarshal(raw, &pkg); err != nil {
		return exemodels.NewPreflightError(roots, exemodels.CodeManifestUnreadable, "manifest.node", "a valid package.json", manifest,
			"package.json is not valid JSON: "+err.Error(), "Fix package.json, then retry.")
	}
	output, err := probeVersion(ctx, base, searchPath, timeout, nil, "node", "--version")
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return exemodels.NewPreflightError(roots, exemodels.CodeProbeFailed, "node.version", "a working Node.js", manifest,
			err.Error(), "Run `node --version` in the repository to see the error, then retry.")
	}
	actual := strings.TrimSpace(output)
	major, err := strconv.Atoi(strings.Split(strings.TrimPrefix(actual, "v"), ".")[0])
	if err != nil {
		return exemodels.NewPreflightError(roots, exemodels.CodeNodeVersion, "node.version", "a recognizable Node.js version", manifest,
			"node --version printed "+actual, "Run `node --version` in the repository to see what it prints, then retry.")
	}
	unmet := func(requirement string) error {
		return exemodels.NewPreflightError(roots, exemodels.CodeNodeVersion, "node.version", "Node.js "+requirement, manifest,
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
			return exemodels.NewPreflightError(roots, exemodels.CodeManifestUnreadable, "manifest.node", "a readable "+filename, manifest,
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
var nodeConstraint = regexp.MustCompile(`^(>=|>|<=|<|\^|~|=)?v?(\d+)(?:\.(\d+|[xX*]))?(?:\.(\d+|[xX*]))?$`)

// operatorSpace and hyphenRange normalise the forms npm accepts, ">= 18" and
// "18 - 24", before clauses are split on spaces.
var operatorSpace = regexp.MustCompile(`(>=|<=|>|<|=|\^|~)\s+`)
var hyphenRange = regexp.MustCompile(`^(\S+)\s+-\s+(\S+)$`)

// nodeAlias reports whether a version file names a release line ("node",
// "lts/*", "lts/jod") rather than a version. Only a release index can resolve
// it, so preflight does not judge it.
func nodeAlias(requirement string) bool {
	r := strings.ToLower(strings.TrimSpace(requirement))
	switch r {
	case "node", "stable", "latest", "current", "system":
		return true
	}
	return strings.HasPrefix(r, "lts/")
}

// checkNodeEngine reports whether a Node version satisfies a requirement
// written as npm's engines field or a version file reads it: alternatives
// joined by "||", clauses joined by spaces, partial versions ("24", "24.x")
// standing for every version they name, and hyphen ranges.
func checkNodeEngine(actual, requirement string) error {
	if nodeAlias(requirement) {
		return nil
	}
	current := "go" + strings.TrimPrefix(strings.TrimSpace(actual), "v")
	for _, alternative := range strings.Split(requirement, "||") {
		alternative = strings.TrimSpace(alternative)
		if alternative == "" || alternative == "*" || strings.EqualFold(alternative, "x") {
			return nil
		}
		if m := hyphenRange.FindStringSubmatch(alternative); m != nil {
			alternative = ">=" + m[1] + " <=" + m[2]
		}
		alternative = operatorSpace.ReplaceAllString(alternative, "$1")
		valid := true
		for _, clause := range strings.Fields(alternative) {
			if !nodeClause(current, clause) {
				valid = false
				break
			}
		}
		if valid {
			return nil
		}
	}
	return fmt.Errorf("preflight: Node %s does not satisfy supported engine constraint %q", actual, requirement)
}

// nodeClause checks one comparator. A missing or wildcard minor or patch
// makes the version partial: "<=24" means below 25.0.0, "~24" means 24.x and
// "24.1" means 24.1.x, as npm reads them.
func nodeClause(current, clause string) bool {
	m := nodeConstraint.FindStringSubmatch(clause)
	if m == nil {
		return false
	}
	wild := func(part string) bool { return part == "" || part == "x" || part == "X" || part == "*" }
	major, _ := strconv.Atoi(m[2])
	minor, patch := 0, 0
	partial := 0 // 2: major only, 1: major and minor, 0: full version
	switch {
	case wild(m[3]):
		partial = 2
	case wild(m[4]):
		minor, _ = strconv.Atoi(m[3])
		partial = 1
	default:
		minor, _ = strconv.Atoi(m[3])
		patch, _ = strconv.Atoi(m[4])
	}
	lower := fmt.Sprintf("go%d.%d.%d", major, minor, patch)
	// next is the first version past the one the clause names.
	next := fmt.Sprintf("go%d.%d.%d", major, minor, patch+1)
	switch partial {
	case 2:
		next = fmt.Sprintf("go%d.0.0", major+1)
	case 1:
		next = fmt.Sprintf("go%d.%d.0", major, minor+1)
	}
	at := func(v string) int { return version.Compare(current, v) }
	switch m[1] {
	case ">=":
		return at(lower) >= 0
	case ">":
		return at(next) >= 0
	case "<=":
		return at(next) < 0
	case "<":
		return at(lower) < 0
	case "^":
		upper := fmt.Sprintf("go%d.0.0", major+1)
		if major == 0 && partial < 2 {
			upper = fmt.Sprintf("go0.%d.0", minor+1)
			if minor == 0 && partial == 0 {
				upper = fmt.Sprintf("go0.0.%d", patch+1)
			}
		}
		return at(lower) >= 0 && at(upper) < 0
	case "~":
		upper := fmt.Sprintf("go%d.%d.0", major, minor+1)
		if partial == 2 {
			upper = fmt.Sprintf("go%d.0.0", major+1)
		}
		return at(lower) >= 0 && at(upper) < 0
	}
	return at(lower) >= 0 && at(next) < 0
}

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
