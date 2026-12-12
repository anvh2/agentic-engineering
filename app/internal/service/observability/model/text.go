package observability

import (
	"errors"
	"strings"
)

// prohibitedText are the markers of a credential. Telemetry text carrying one
// is refused whole rather than redacted, so a secret never reaches the store.
var prohibitedText = []string{"bearer ", "-----begin ", "api_key=", "password=", "access_token=", "sk-ant-", "ghp_", "github_pat_"}

// ValidateText checks a free-text telemetry field (a trace, span or event
// name): bounded, one line, and free of credential markers.
func ValidateText(value string) error {
	if len(value) > 512 || strings.ContainsAny(value, "\r\n\x00") {
		return errors.New("invalid telemetry text length or control character")
	}
	lower := strings.ToLower(value)
	for _, marker := range prohibitedText {
		if strings.Contains(lower, marker) {
			return errors.New("telemetry text contains prohibited content")
		}
	}
	return nil
}
