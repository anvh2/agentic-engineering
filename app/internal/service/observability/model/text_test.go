package observability

import (
	"strings"
	"testing"
)

func TestValidateTextRefusesCredentialMarkersAndUnboundedText(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		ok          bool
	}{
		{"plain", "FIX-01 Add a changelog", true},
		{"mentions a token without a marker", "FIX-02 Rotate the access token", true},
		{"bearer header", "Authorization: Bearer abc", false},
		{"bearer in a title", "FIX-03 Fix bearer token handling", false},
		{"mixed case", "FIX-04 BEARER thing", false},
		{"pem block", "-----BEGIN PRIVATE KEY-----", false},
		{"key assignment", "API_KEY=abc", false},
		{"password assignment", "password=hunter2", false},
		{"anthropic key", "sk-ant-abc", false},
		{"github token", "ghp_abc", false},
		{"newline", "two\nlines", false},
		{"nul", "a\x00b", false},
		{"too long", strings.Repeat("x", 513), false},
		{"longest allowed", strings.Repeat("x", 512), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateText(tc.value); (err == nil) != tc.ok {
				t.Fatalf("ValidateText(%q) = %v, want ok=%t", tc.value, err, tc.ok)
			}
		})
	}
}
