package environment

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const instructionFileThreshold = 16 << 10

type instructionFile struct {
	Path            string
	Bytes           int64
	EstimatedTokens int64
	Rule            string
}

const (
	ruleClaudeAncestor = "Claude Code loads CLAUDE.md from parent directories"
	ruleClaudeUser     = "Claude Code loads the user's ~/.claude/CLAUDE.md"
	ruleCodexHome      = "Codex loads the global ~/.codex/AGENTS.md"
)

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

func instructionWarning(file instructionFile, home string) string {
	path := file.Path
	if home != "" && strings.HasPrefix(path, home+string(filepath.Separator)) {
		path = "~" + strings.TrimPrefix(path, home)
	}
	return fmt.Sprintf("%s is %d KB (about %d tokens if loaded, estimated from size). %s, so a new session may start with it; whether one did is not observed. The application does not edit it.",
		path, file.Bytes>>10, file.EstimatedTokens, file.Rule)
}

func InstructionWarnings(worktree, home string) []string {
	var warnings []string
	for _, file := range oversizedInstructionFiles(worktree, home) {
		warnings = append(warnings, instructionWarning(file, home))
	}
	return warnings
}
