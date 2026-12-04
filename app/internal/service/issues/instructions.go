package issues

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

// instructionFile is a file the native harnesses may read as standing context.
type instructionFile struct {
	Path            string
	Bytes           int64
	EstimatedTokens int64 // bytes / 4: an ESTIMATE, not a tokenizer count
}

// instructionFileNames are the names native harnesses are documented or observed
// to read as project or user instructions. Whether a particular harness version
// loads a given one is not asserted here; this only reports what is on disk.
var instructionFileNames = []string{"AGENTS.md", "CLAUDE.md", filepath.Join(".claude", "CLAUDE.md"), filepath.Join(".codex", "AGENTS.md")}

// oversizedInstructionFiles lists instruction files that sit in the ancestor
// directories of a worktree (and in the user's home) and are larger than the
// threshold. It only reads file metadata; it never edits, moves or loads
// anything, and it never follows a symbolic link out of the directory it is
// listing.
func oversizedInstructionFiles(worktree, home string) []instructionFile {
	var found []instructionFile
	seen := map[string]bool{}
	check := func(directory string) {
		for _, name := range instructionFileNames {
			path := filepath.Join(directory, name)
			if seen[path] {
				continue
			}
			seen[path] = true
			info, err := os.Lstat(path)
			if err != nil || !info.Mode().IsRegular() || info.Size() < instructionFileThreshold {
				continue
			}
			found = append(found, instructionFile{Path: path, Bytes: info.Size(), EstimatedTokens: info.Size() / 4})
		}
	}
	// Ancestors only: the worktree's own files are the project's instructions
	// and are meant to be loaded.
	for directory := filepath.Dir(filepath.Clean(worktree)); ; directory = filepath.Dir(directory) {
		check(directory)
		if parent := filepath.Dir(directory); parent == directory {
			break
		}
	}
	if home != "" {
		check(home)
	}
	return found
}

// instructionWarning is the Execution Log text for one oversized file.
func instructionWarning(file instructionFile, home string) string {
	path := file.Path
	if home != "" && strings.HasPrefix(path, home+string(filepath.Separator)) {
		path = "~" + strings.TrimPrefix(path, home)
	}
	return fmt.Sprintf("%s is %d KB (about %d tokens, estimated) and sits above the worktree; native harnesses may load it into every session they start. The application does not edit it.",
		path, file.Bytes>>10, file.EstimatedTokens)
}
