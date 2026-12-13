package agent

import (
	"bytes"
	"regexp"
)

const redacted = "[REDACTED]"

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

func redactLine(line []byte, token string) []byte {
	if token != "" {
		line = bytes.ReplaceAll(line, []byte(token), []byte(redacted))
	}
	for _, pattern := range secretPatterns {
		line = pattern.ReplaceAllLiteral(line, []byte(redacted))
	}
	return bearerPattern.ReplaceAll(line, []byte("${1}"+redacted))
}

func Redact(text, token string) string {
	return string(redactLine([]byte(text), token))
}

func RedactEvent(ev Event, token string) Event {
	ev.Raw = redactLine(ev.Raw, token)
	return ev
}
