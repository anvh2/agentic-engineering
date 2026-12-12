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

// findClaudeTranscript returns the one transcript of a session under the
// homes. The session ID comes from the native stream and is validated before it
// is used in a path pattern; none or several matches are not guessed between.
func findClaudeTranscript(homes []string, sessionID string) (string, bool) {
	if !threadIDPattern.MatchString(sessionID) {
		return "", false
	}
	var found []string
	for _, home := range homes {
		if !filepath.IsAbs(home) {
			continue
		}
		matches, err := filepath.Glob(filepath.Join(home, "projects", "*", sessionID+".jsonl"))
		if err != nil {
			return "", false
		}
		found = append(found, matches...)
	}
	if len(found) != 1 {
		return "", false
	}
	return found[0], true
}

// claudeTranscript follows a session transcript while a turn runs, for the
// final output count of each main-thread request: a stream event carries the
// output counted so far, the transcript the request's final usage. It reads
// only what was appended since its last read, never an unfinished line, and
// stops for good when the file is replaced or exceeds the read bound.
type claudeTranscript struct {
	homes   []string
	path    string
	offset  int64
	outputs map[string]int64 // final output by message ID, until reported
	failed  bool
}

func newClaudeTranscript(homes []string) *claudeTranscript {
	return &claudeTranscript{homes: homes, outputs: map[string]int64{}}
}

// finalOutputs returns the final output count of each main-thread request of
// the session the transcript holds so far. The caller deletes what it reported.
func (t *claudeTranscript) finalOutputs(sessionID string) map[string]int64 {
	if t.failed {
		return t.outputs
	}
	if t.path == "" {
		path, ok := findClaudeTranscript(t.homes, sessionID)
		if !ok {
			return t.outputs // not written yet, or ambiguous: asked again later
		}
		t.path = path
	}
	t.read(sessionID)
	return t.outputs
}

func (t *claudeTranscript) read(sessionID string) {
	file, err := os.Open(t.path)
	if err != nil {
		return
	}
	defer func() { _ = file.Close() }() // Read only: a failed close loses nothing.
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxRolloutBytes || info.Size() < t.offset {
		t.failed = true
		return
	}
	if _, err := file.Seek(t.offset, io.SeekStart); err != nil {
		return
	}
	reader := bufio.NewReader(io.LimitReader(file, info.Size()-t.offset))
	for {
		line, consumed, complete := readCompleteLine(reader)
		if !complete {
			return // the unfinished last line is read again once it is finished
		}
		t.offset += int64(consumed)
		var record claudeRecord
		if json.Unmarshal(line, &record) != nil || record.Type != "assistant" || record.SessionID != sessionID || record.IsSidechain ||
			record.Message.ID == "" || record.Message.Usage == nil || record.Message.Usage.Output == nil || strings.HasPrefix(record.Message.Model, "<") {
			continue
		}
		// A request is written as several lines; the last one has its final counters.
		if _, known := t.outputs[record.Message.ID]; known || len(t.outputs) < nativeIDLimit {
			t.outputs[record.Message.ID] = *record.Message.Usage.Output
		}
	}
}

// readCompleteLine reads one line and reports the bytes it consumed and
// whether the line was finished by a newline. A line over the bound is
// consumed and returned empty.
func readCompleteLine(reader *bufio.Reader) (line []byte, consumed int, complete bool) {
	oversized := false
	for {
		chunk, err := reader.ReadSlice('\n')
		consumed += len(chunk)
		if !oversized && len(line)+len(chunk) <= maxRolloutLine {
			line = append(line, chunk...)
		} else {
			oversized, line = true, nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return line, consumed, err == nil
	}
}

// InterruptedClaudeUsage reads, from Claude Code's own transcript, what a turn
// used that the application lost: the main-thread requests recorded from
// started until before ended, which is zero when no later turn of the session
// is known. The counters are a lower bound per model (PARTIAL): a request in
// flight, subagents and the cost are not in them. It returns nil when the
// transcript is missing, ambiguous, unreadable or holds no such request, so
// unknown usage is never mistaken for none.
func InterruptedClaudeUsage(homes []string, sessionID string, started, ended time.Time) []Usage {
	if started.IsZero() {
		return nil
	}
	path, ok := findClaudeTranscript(homes, sessionID)
	if !ok {
		return nil
	}
	file, err := os.Open(path)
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
				Provider:             Claude,
				Model:                record.Message.Model,
				Partial:              true,
				NormalizationVersion: NormalizationVersion,
				UncachedInput:        new(int64),
				CacheRead:            new(int64),
				CacheWrite:           new(int64),
				Output:               new(int64),
				PeakContext:          new(int64),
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
