package chat

import (
	"reflect"
	"slices"
	"testing"
)

func TestNativeArgsScopedReadOnly(t *testing.T) {
	tests := []struct {
		name       string
		standalone bool
		want       []string
	}{
		{
			name:       "Claude",
			standalone: true,
			want: []string{
				"-p", "--tools", "Read,Grep,Glob",
				"--output-format", "stream-json", "--verbose", "--include-partial-messages",
			},
		},
		{
			name:       "Codex",
			standalone: true,
			want: []string{
				"exec", "--sandbox", "read-only", "--json", "--skip-git-repo-check", "-",
			},
		},
		{
			name: "Codex",
			want: []string{"exec", "--sandbox", "read-only", "--json", "-"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := nativeArgs(tt.name, "", tt.standalone)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("args=%v, want=%v", got, tt.want)
			}
		})
	}
	if got := nativeArgs("Codex", "gpt-test", true); !slices.Contains(got, "gpt-test") {
		t.Fatalf("model override not passed: %v", got)
	}
}
