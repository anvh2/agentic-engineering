package agent

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// SessionMissing reports whether a harness refused to resume because it no
// longer holds the session. It refuses before any model request, so a new
// session can take the turn over.
func SessionMissing(nativeError string) bool {
	text := strings.ToLower(nativeError)
	return strings.Contains(text, "no conversation found with session id") || // Claude Code
		strings.Contains(text, "no rollout found for thread id") // Codex
}

var releasePattern = regexp.MustCompile(`(\d+)\.(\d+)(?:\.(\d+))?`)

// ResumesAcross reports whether a harness that is now at one release can go on
// with a session it last used at another: the same release, or a later one of
// the same major version. A harness reads the sessions of its earlier
// releases; nothing says that it reads those of a later one.
func ResumesAcross(then, now string) bool {
	if then == now {
		return true
	}
	last, current := release(then), release(now)
	return last != nil && current != nil && last[0] == current[0] && slices.Compare(current, last) >= 0
}

func release(version string) []int {
	match := releasePattern.FindStringSubmatch(version)
	if match == nil {
		return nil
	}
	parts := make([]int, 0, 3)
	for _, digits := range match[1:] {
		n, err := strconv.Atoi(cmp.Or(digits, "0"))
		if err != nil {
			return nil
		}
		parts = append(parts, n)
	}
	return parts
}
