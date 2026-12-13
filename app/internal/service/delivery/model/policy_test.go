package delivery

import (
	"slices"
	"testing"
)

func TestPolicy(t *testing.T) {
	tests := []struct {
		policy     Policy
		valid      bool
		remote     bool
		operations []OperationKind
	}{
		{policy: KeepIsolated, valid: true},
		{policy: ExportPatches, valid: true, operations: []OperationKind{ExportPatch}},
		{policy: LocalCommits, valid: true, operations: []OperationKind{Commit}},
		{
			policy:     PullRequests,
			valid:      true,
			remote:     true,
			operations: []OperationKind{Commit, Push, CreatePullRequest},
		},
		{policy: "", valid: false},
		{policy: "FORCE_PUSH", valid: false},
	}
	for _, test := range tests {
		t.Run(string(test.policy), func(t *testing.T) {
			if got := test.policy.Valid(); got != test.valid {
				t.Fatalf("Valid() = %v, want %v", got, test.valid)
			}
			if got := test.policy.Remote(); got != test.remote {
				t.Fatalf("Remote() = %v, want %v", got, test.remote)
			}
			if got := test.policy.Operations(); !slices.Equal(got, test.operations) {
				t.Fatalf("Operations() = %v, want %v", got, test.operations)
			}
		})
	}
}

func TestNoPolicyReachesBeyondTheDraftPullRequest(t *testing.T) {
	for _, policy := range []Policy{KeepIsolated, ExportPatches, LocalCommits, PullRequests} {
		for _, operation := range policy.Operations() {
			if !slices.Contains([]OperationKind{ExportPatch, Commit, Push, CreatePullRequest}, operation) {
				t.Fatalf("%s runs %s, which is not a delivery step", policy, operation)
			}
		}
	}
}
