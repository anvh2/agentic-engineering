package issues

import (
	"errors"
	"os"
	"regexp"
	"strings"
	"unicode"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// preflightPhase is the trace step and Execution Log phase of the environment
// check.
const preflightPhase = "environment.preflight"

// Stable preflight codes. They are identifiers, safe for telemetry.
const (
	codeToolMissing         = "PREFLIGHT_TOOL_MISSING"
	codeGoVersion           = "PREFLIGHT_GO_VERSION"
	codeGoToolchainMissing  = "PREFLIGHT_GO_TOOLCHAIN_UNAVAILABLE"
	codeNodeVersion         = "PREFLIGHT_NODE_VERSION"
	codeManifestUnreadable  = "PREFLIGHT_MANIFEST_UNREADABLE"
	codeWorkspaceNotWritten = "PREFLIGHT_WORKSPACE_NOT_WRITABLE"
	codeProbeFailed         = "PREFLIGHT_PROBE_FAILED"
	codeHarnessPathUnknown  = "PREFLIGHT_HARNESS_PATH_UNVERIFIED"
	codeUnsupportedEffort   = "PREFLIGHT_EFFORT_UNSUPPORTED"
	codeSkillExclusion      = "PREFLIGHT_SKILL_EXCLUSION_UNSUPPORTED"
)

const maxDiagnosticRunes = 400

// PreflightError is a failed environment requirement. Its fields are already
// sanitized: they may be persisted and shown to the Director. The public
// error stays the catalog code, so the text never leaves through the
// desktop or MCP error contract.
type PreflightError struct {
	Code        string // stable identifier, e.g. PREFLIGHT_NODE_VERSION
	Key         string // telemetry-safe requirement identifier, e.g. node.version
	Requirement string // what the repository needs, e.g. "Go >= 1.26.11"
	Repository  string // repository name, when known
	Agent       string // agent whose environment failed, e.g. "Matthew (Reviewer, Codex)"
	Path        string // manifest directory relative to the worktree
	Detail      string // what was actually found
	Remediation string // what the Director can do about it
}

func (e *PreflightError) Error() string {
	return "preflight [" + e.Code + "]: " + e.Detail
}

// Unwrap maps the failure to its catalog code.
func (e *PreflightError) Unwrap() error { return erp.IssuePreflightFailed }

// Report is the Execution Log entry for the failure.
func (e *PreflightError) Report() string {
	parts := []string{"Failed at " + preflightPhase + " [" + e.Code + "]: " + e.Detail}
	if e.Requirement != "" {
		parts = append(parts, "Requirement: "+e.Requirement)
	}
	if e.Agent != "" {
		parts = append(parts, "Agent: "+e.Agent)
	}
	if e.Repository != "" {
		where := e.Repository
		if e.Path != "" && e.Path != "." {
			where += " (" + e.Path + ")"
		}
		parts = append(parts, "Repository: "+where)
	}
	if e.Remediation != "" {
		parts = append(parts, "Remediation: "+e.Remediation)
	}
	return strings.Join(parts, ". ")
}

// preflightFailure returns the preflight diagnostic carried by err, if any.
func preflightFailure(err error) *PreflightError {
	var failure *PreflightError
	if errors.As(err, &failure) {
		return failure
	}
	return nil
}

// newPreflightError builds a sanitized diagnostic. roots are checkout
// directories to hide from the text.
func newPreflightError(roots []string, code, key, requirement, manifest, detail, remediation string) *PreflightError {
	return &PreflightError{
		Code: code, Key: key,
		Requirement: sanitizeDiagnostic(requirement, roots...),
		Path:        sanitizeDiagnostic(manifest, roots...),
		Detail:      sanitizeDiagnostic(detail, roots...),
		Remediation: sanitizeDiagnostic(remediation, roots...),
	}
}

var secretPattern = regexp.MustCompile(`(?i)(bearer\s+\S+|(?:api[_-]?key|password|access[_-]?token|secret|token)=\S+|sk-ant-\S+|ghp_\S+|github_pat_\S+|-----begin[^\n]*)`)

// sanitizeDiagnostic makes tool output fit for persistence and display:
// checkout paths and the home directory are replaced, credential-shaped text is
// removed, control characters and line breaks are collapsed, and the length is
// bounded.
func sanitizeDiagnostic(text string, roots ...string) string {
	for _, root := range roots {
		if root != "" && root != "/" {
			text = strings.ReplaceAll(text, root, "<worktree>")
		}
	}
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		text = strings.ReplaceAll(text, home, "~")
	}
	text = secretPattern.ReplaceAllString(text, "[redacted]")
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
	text = strings.Join(strings.Fields(text), " ")
	if runes := []rune(text); len(runes) > maxDiagnosticRunes {
		text = string(runes[:maxDiagnosticRunes-1]) + "…"
	}
	return text
}

// identifier reduces a name to the telemetry identifier alphabet.
func identifier(value string) string {
	value = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._:/-", r) {
			return r
		}
		return '_'
	}, value)
	if len(value) > 128 {
		value = value[:128]
	}
	return value
}
