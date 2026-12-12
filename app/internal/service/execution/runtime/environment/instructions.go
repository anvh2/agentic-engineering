package environment

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// instructionFileThreshold is the size above which an instruction file outside
// the worktree is worth telling the Director about. Harnesses may load such a
// file into every session they start, and its size is paid on every first
// request of a new session.
const instructionFileThreshold = 16 << 10

// instructionFile is a file a native harness's documented loading rules
// would load as standing context.
type instructionFile struct {
	Path            string
	Bytes           int64
	EstimatedTokens int64  // bytes / 4: an ESTIMATE, not a tokenizer count
	Rule            string // which harness rule would load it
}

// Loading rules, per harness. Only these are reported: a file no rule loads is
// not context, whatever its name or size (AEP-08 Attempt 2 warned about a
// 143 KB ~/AGENTS.md that neither harness loads).
//
//   - Claude Code reads CLAUDE.md (and .claude/CLAUDE.md) from the working
//     directory and each parent directory, plus the user's ~/.claude/CLAUDE.md.
//     It does not read AGENTS.md: Claude Code 2.1.59 has no reference to it.
//   - Codex reads AGENTS.md only from the repository root down to the working
//     directory, plus $CODEX_HOME/AGENTS.md. A linked worktree is its own
//     repository root, so no AGENTS.md above it is in scope.
//
// A file matched by a rule is still only a candidate: whether a given session
// loaded it is not observed here, and its size is never added to any count.
const (
	ruleClaudeAncestor = "Claude Code loads CLAUDE.md from parent directories"
	ruleClaudeUser     = "Claude Code loads the user's ~/.claude/CLAUDE.md"
	ruleCodexHome      = "Codex loads the global ~/.codex/AGENTS.md"
)

// oversizedInstructionFiles lists instruction files above a worktree or in the
// user's home that a harness rule would load and that are larger than the
// threshold. It only reads file metadata; it never edits, moves or loads
// anything, and it never follows a symbolic link out of the directory it is
// listing.
func oversizedInstructionFiles(worktree, home string) []instructionFile {
	var found []instructionFile
	seen := map[string]bool{}
	check := func(path, rule string) {
		if seen[path] {
			return
		}
		seen[path] = true
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() < instructionFileThreshold {
			return
		}
		found = append(found, instructionFile{Path: path, Bytes: info.Size(), EstimatedTokens: info.Size() / 4, Rule: rule})
	}
	// Ancestors only: the worktree's own files are the project's instructions
	// and are meant to be loaded.
	for directory := filepath.Dir(filepath.Clean(worktree)); ; directory = filepath.Dir(directory) {
		check(filepath.Join(directory, "CLAUDE.md"), ruleClaudeAncestor)
		check(filepath.Join(directory, ".claude", "CLAUDE.md"), ruleClaudeAncestor)
		if parent := filepath.Dir(directory); parent == directory {
			break
		}
	}
	if home != "" {
		check(filepath.Join(home, ".claude", "CLAUDE.md"), ruleClaudeUser)
		check(filepath.Join(home, ".codex", "AGENTS.md"), ruleCodexHome)
	}
	return found
}

// instructionWarning is the Execution Log text for one oversized file.
func instructionWarning(file instructionFile, home string) string {
	path := file.Path
	if home != "" && strings.HasPrefix(path, home+string(filepath.Separator)) {
		path = "~" + strings.TrimPrefix(path, home)
	}
	return fmt.Sprintf("%s is %d KB (about %d tokens if loaded, estimated from size). %s, so a new session may start with it; whether one did is not observed. The application does not edit it.",
		path, file.Bytes>>10, file.EstimatedTokens, file.Rule)
}

// InstructionWarnings describes the oversized instruction files a harness would
// load for worktree, given the user's home directory.
func InstructionWarnings(worktree, home string) []string {
	var warnings []string
	for _, file := range oversizedInstructionFiles(worktree, home) {
		warnings = append(warnings, instructionWarning(file, home))
	}
	return warnings
}
