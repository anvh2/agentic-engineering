package agent

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// claudeRecord is the part of a Claude Code session transcript line that
// carries usage. One model request is written as several lines with the same
// message ID; the last one has its final counters.
type claudeRecord struct {
	Type        string    `json:"type"`
	SessionID   string    `json:"sessionId"`
	Timestamp   time.Time `json:"timestamp"`
	IsSidechain bool      `json:"isSidechain"`
	Message     struct {
		ID    string `json:"id"`
		Model string `json:"model"`
		Usage *struct {
			Input      *int64 `json:"input_tokens"`
			CacheRead  *int64 `json:"cache_read_input_tokens"`
			CacheWrite *int64 `json:"cache_creation_input_tokens"`
			Output     *int64 `json:"output_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

// ClaudeHomes lists the directories Claude Code may keep its sessions in.
func ClaudeHomes() []string {
	if home := os.Getenv("CLAUDE_CONFIG_DIR"); home != "" {
		return []string{home}
	}
	user, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []string{filepath.Join(user, ".claude")}
}

// InterruptedClaudeUsage reads, from Claude Code's own transcript, what a turn
// used that the application lost: the main-thread requests recorded from
// started until before ended, which is zero when no later turn of the session
// is known. The counters are a lower bound per model (PARTIAL): a request in
// flight, subagents and the cost are not in them. It returns nil when the
// transcript is missing, ambiguous, unreadable or holds no such request, so
// unknown usage is never mistaken for none.
func InterruptedClaudeUsage(homes []string, sessionID string, started, ended time.Time) []Usage {
	if !threadIDPattern.MatchString(sessionID) || started.IsZero() {
		return nil
	}
	var found []string
	for _, home := range homes {
		if !filepath.IsAbs(home) {
			continue
		}
		matches, err := filepath.Glob(filepath.Join(home, "projects", "*", sessionID+".jsonl"))
		if err != nil {
			return nil
		}
		found = append(found, matches...)
	}
	if len(found) != 1 {
		return nil
	}
	file, err := os.Open(found[0])
	if err != nil {
		return nil
	}
	defer func() { _ = file.Close() }() // Read only: a failed close loses nothing.
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() || info.Size() > maxRolloutBytes {
		return nil
	}
	requests := map[string]claudeRecord{}
	reader := bufio.NewReader(file)
	for {
		line, err := readBoundedLine(reader)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil
		}
		// A line cut off by the crash does not decode and is skipped.
		var record claudeRecord
		if json.Unmarshal(line, &record) == nil && record.Type == "assistant" && record.SessionID == sessionID && !record.IsSidechain &&
			record.Message.ID != "" && record.Message.Usage != nil && !strings.HasPrefix(record.Message.Model, "<") &&
			!record.Timestamp.Before(started) && (ended.IsZero() || record.Timestamp.Before(ended)) {
			requests[record.Message.ID] = record
		}
		if err != nil {
			break
		}
	}
	byModel := map[string]*Usage{}
	for _, record := range requests {
		counters := record.Message.Usage
		if counters.Input == nil || counters.CacheRead == nil || counters.CacheWrite == nil || counters.Output == nil {
			return nil // an unknown shape is not guessed
		}
		u := byModel[record.Message.Model]
		if u == nil {
			u = &Usage{
				Provider: Claude, Model: record.Message.Model, Partial: true, NormalizationVersion: NormalizationVersion,
				UncachedInput: new(int64), CacheRead: new(int64), CacheWrite: new(int64), Output: new(int64), PeakContext: new(int64),
			}
			byModel[record.Message.Model] = u
		}
		*u.UncachedInput += *counters.Input
		*u.CacheRead += *counters.CacheRead
		*u.CacheWrite += *counters.CacheWrite
		*u.Output += *counters.Output
		*u.PeakContext = max(*u.PeakContext, *counters.Input+*counters.CacheRead+*counters.CacheWrite)
	}
	usage := make([]Usage, 0, len(byModel))
	for _, u := range byModel {
		usage = append(usage, *u)
	}
	slices.SortFunc(usage, func(a, b Usage) int { return strings.Compare(a.Model, b.Model) })
	return usage
}
