package delivery

import (
	"errors"
	"testing"
)

func TestRepositoryTransitions(t *testing.T) {
	all := []RepositoryStatus{Pending, Preparing, Committing, Pushing, PROpen, Verifying, ReadyToMerge, Merging, Completed, Blocked, Failed}
	allowed := map[[2]RepositoryStatus]bool{
		{Pending, Preparing}: true, {Pending, Committing}: true, {Pending, Completed}: true, {Pending, Blocked}: true, {Pending, Failed}: true,
		{Preparing, Completed}: true, {Preparing, Blocked}: true, {Preparing, Failed}: true,
		{Committing, Completed}: true, {Committing, Pushing}: true, {Committing, Blocked}: true, {Committing, Failed}: true,
		{Pushing, PROpen}: true, {Pushing, Blocked}: true, {Pushing, Failed}: true,
		{PROpen, Verifying}: true, {PROpen, Blocked}: true, {PROpen, Failed}: true, {PROpen, Completed}: true,
		{Verifying, PROpen}: true, {Verifying, ReadyToMerge}: true, {Verifying, Blocked}: true, {Verifying, Failed}: true, {Verifying, Completed}: true,
		{ReadyToMerge, Verifying}: true, {ReadyToMerge, Merging}: true, {ReadyToMerge, Blocked}: true, {ReadyToMerge, Failed}: true, {ReadyToMerge, Completed}: true,
		{Merging, Completed}: true, {Merging, Verifying}: true, {Merging, Blocked}: true, {Merging, Failed}: true,
		{Blocked, Pending}: true, {Blocked, Failed}: true,
		{Failed, Pending}: true,
	}
	for _, from := range all {
		for _, to := range all {
			want := from == to || allowed[[2]RepositoryStatus{from, to}]
			if got := from.Allows(to); got != want {
				t.Errorf("%s -> %s: Allows = %v, want %v", from, to, got, want)
			}
		}
	}
}

func TestMergeOnlyFromReadyToMerge(t *testing.T) {
	for _, from := range []RepositoryStatus{Pending, Preparing, Committing, Pushing, PROpen, Verifying, Blocked, Failed, Completed} {
		if from.Allows(Merging) {
			t.Fatalf("%s must not reach MERGING without passing READY_TO_MERGE", from)
		}
	}
}

func TestTransit(t *testing.T) {
	next, err := Pending.Transit(Committing)
	if err != nil || next != Committing {
		t.Fatalf("Transit() = %s, %v", next, err)
	}
	next, err = Completed.Transit(Pending)
	if !errors.Is(err, ErrTransition) || next != Completed {
		t.Fatalf("a completed delivery left COMPLETED: %s, %v", next, err)
	}
}

func TestDeriveGroup(t *testing.T) {
	tests := []struct {
		name         string
		repositories []RepositoryStatus
		want         GroupStatus
	}{
		{name: "no changed repository", want: GroupCompleted},
		{
			name:         "all completed",
			repositories: []RepositoryStatus{Completed, Completed},
			want:         GroupCompleted,
		},
		{name: "nothing started", repositories: []RepositoryStatus{Pending, Pending}, want: GroupPending},
		{
			name:         "in flight wins",
			repositories: []RepositoryStatus{Completed, Failed, Pushing},
			want:         Running,
		},
		{
			name:         "waiting for merge",
			repositories: []RepositoryStatus{ReadyToMerge, Completed},
			want:         Running,
		},
		{name: "between stages", repositories: []RepositoryStatus{Completed, Pending}, want: Running},
		{name: "partial success", repositories: []RepositoryStatus{Completed, Failed}, want: PartialSuccess},
		{
			name:         "partial with blocked",
			repositories: []RepositoryStatus{Completed, Blocked},
			want:         PartialSuccess,
		},
		{name: "only failures", repositories: []RepositoryStatus{Failed, Blocked}, want: GroupFailed},
		{name: "only blocked", repositories: []RepositoryStatus{Blocked, Pending}, want: GroupBlocked},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := DeriveGroup(test.repositories); got != test.want {
				t.Fatalf("DeriveGroup(%v) = %s, want %s", test.repositories, got, test.want)
			}
		})
	}
}

func TestValidity(t *testing.T) {
	if !Failed.Valid() || RepositoryStatus("MERGED").Valid() {
		t.Fatal("repository status validity does not follow the transition table")
	}
	if !GroupPending.Valid() || GroupStatus("DONE").Valid() {
		t.Fatal("group status validity is wrong")
	}
	if !RecoveryWaiting.Valid() || RecoveryClass("SOON").Valid() {
		t.Fatal("recovery class validity is wrong")
	}
}
