package workflow

import (
	"fmt"
	"slices"
	"time"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
)

type turnInterval struct {
	start time.Time
	end   time.Time
}

// turnTiming measures the envelope of recorded, completed turns in this
// attempt. Overlapping turns count once; gaps are unattributed, not model
// queue time. Incomplete intervals make an apparent gap untrustworthy.
func turnTiming(turns []executionapi.Turn) string {
	if len(turns) == 0 {
		return ""
	}
	intervals := make([]turnInterval, 0, len(turns))
	for _, turn := range turns {
		if turn.CreatedAt.IsZero() || turn.EndedAt == nil || turn.EndedAt.Before(turn.CreatedAt) {
			return "Turn timing unavailable: incomplete or invalid timestamps in the retained attempt turns. "
		}
		intervals = append(intervals, turnInterval{start: turn.CreatedAt, end: *turn.EndedAt})
	}
	slices.SortFunc(intervals, func(a, b turnInterval) int { return a.start.Compare(b.start) })
	start, end := intervals[0].start, intervals[0].end
	var occupied time.Duration
	for _, interval := range intervals[1:] {
		if interval.start.After(end) {
			occupied += end.Sub(start)
			start, end = interval.start, interval.end
		} else if interval.end.After(end) {
			end = interval.end
		}
	}
	occupied += end.Sub(start)
	elapsed := end.Sub(intervals[0].start)
	return fmt.Sprintf("Recorded attempt turn envelope (%d completed turns): elapsed %d ms, occupied by turns %d ms, between-turn gaps %d ms (unattributed; excludes pre-first/post-last time). ",
		len(intervals), elapsed.Milliseconds(), occupied.Milliseconds(), (elapsed-occupied).Milliseconds())
}
