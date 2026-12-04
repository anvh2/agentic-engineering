package agent

import (
	"bytes"
	"regexp"
)

const redacted = "[REDACTED]"

// secretPatterns match credential formats that identify themselves. Each match
// stays within one JSON string, so a redacted event line remains valid JSON.
// Secrets without a recognizable format cannot be found this way; evidence
// files keep restricted permissions for that reason.
var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[^"]*?-----END [A-Z ]*PRIVATE KEY-----`),
	regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`),
	regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{36,}`),
	regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{36,}`),
	regexp.MustCompile(`\bsk-(?:ant-|proj-|svcacct-)?[A-Za-z0-9_-]{32,}`),
	regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`),
	regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}`),
	regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`),
}

var bearerPattern = regexp.MustCompile(`(?i)\b(bearer )[A-Za-z0-9._~+/=-]{16,}`)

// redactLine removes the turn's own token and recognizable credentials from one
// native event line before it reaches evidence, storage or the UI.
func redactLine(line []byte, token string) []byte {
	if token != "" {
		line = bytes.ReplaceAll(line, []byte(token), []byte(redacted))
	}
	for _, pattern := range secretPatterns {
		line = pattern.ReplaceAllLiteral(line, []byte(redacted))
	}
	return bearerPattern.ReplaceAll(line, []byte("${1}"+redacted))
}

// Redact removes the turn's own token and recognizable credentials from text a
// native process produced. The runner applies it to every event and result, so
// a secret cannot reach evidence, storage or the UI through any adapter.
func Redact(text, token string) string {
	return string(redactLine([]byte(text), token))
}

// RedactEvent returns the event with its raw payload redacted.
func RedactEvent(ev Event, token string) Event {
	ev.Raw = redactLine(ev.Raw, token)
	return ev
}
