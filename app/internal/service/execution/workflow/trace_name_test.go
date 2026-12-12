package workflow

import "testing"

// An issue about bearer tokens is an ordinary issue. The telemetry store refuses
// text that looks like a credential, and one refused name loses the whole
// attempt's trace, so the title is left out and the key names the trace.
func TestTraceNameKeepsATitleTheStoreWouldRefuseOutOfTheName(t *testing.T) {
	for _, tc := range []struct{ title, want string }{
		{"Add a changelog", "FIX-01 Add a changelog"},
		{"Fix bearer token handling", "FIX-01"},
		{"Rotate API_KEY=old", "FIX-01"},
		{"two\nlines", "FIX-01"},
	} {
		if got := traceName("FIX-01", tc.title); got != tc.want {
			t.Errorf("traceName(%q) = %q, want %q", tc.title, got, tc.want)
		}
	}
}
