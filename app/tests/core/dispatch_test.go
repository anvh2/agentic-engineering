package core_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
)

// The runtime assigns the task to the assignee, once: repeating it, also at the
// same time, is a no-op, and it never takes a task from another owner.
func TestAssignTaskIsIdempotentAndTakesNothingFromAnotherOwner(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.svc.AssignTask(ctx, f.obj.ID, "any"); !errors.Is(err, erp.Conflict) {
		t.Fatalf("assigning without an assignee = %v, want conflict", err)
	}
	prj, err := f.svc.CreateProject(ctx, "Dispatch", "")
	if err != nil {
		t.Fatal(err)
	}
	wd := t.TempDir()
	obj, err := f.svc.CreateObjective(ctx, core.ObjectiveInput{
		ProjectID: prj.ID,
		Title:     "issue execution",
		Participants: []core.ParticipantInput{
			{Agent: "codex", Role: "Developer", Duty: core.DutyAssignee, Workdir: wd},
			{Agent: "claude", Role: "Reviewer", Duty: core.DutyReviewer, Workdir: wd},
		},
		Tasks: []core.TaskInput{{Title: "implement"}, {Title: "other"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := f.svc.ListTasks(ctx, obj.ID)
	if err != nil {
		t.Fatal(err)
	}
	open := tasks[0]
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := f.svc.AssignTask(ctx, obj.ID, open.ID); err != nil {
				t.Errorf("concurrent assignment: %v", err)
			}
		})
	}
	wg.Wait()
	assigned, err := f.svc.AssignTask(ctx, obj.ID, open.ID)
	if err != nil {
		t.Fatal(err)
	}
	if assigned.Status != core.TaskInProgress || assigned.Owner != "codex-developer" || assigned.Revision != open.Revision+1 {
		t.Fatalf("assigned = %+v", assigned)
	}
	again, err := f.svc.AssignTask(ctx, obj.ID, open.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Revision != assigned.Revision || again.Owner != assigned.Owner || again.Status != assigned.Status {
		t.Fatalf("repeated assignment changed the task: %+v -> %+v", assigned, again)
	}

	// A task the assignee blocked goes on when the Director retries.
	p, _ := f.principal(obj.Participants["codex-developer"])
	blocked, err := f.svc.UpdateTask(ctx, p, core.UpdateTaskInput{TaskID: open.ID, ExpectedRevision: assigned.Revision, Status: core.TaskBlocked, Summary: "waiting"})
	if err != nil {
		t.Fatal(err)
	}
	if resumed, err := f.svc.AssignTask(ctx, obj.ID, open.ID); err != nil || resumed.Status != core.TaskInProgress || resumed.Revision != blocked.Revision+1 {
		t.Fatalf("blocked task after a retry = %+v, %v", resumed, err)
	}

	other := tasks[1]
	if _, err := f.db.Exec(`UPDATE tasks SET status = 'IN_PROGRESS', owner_username = 'someone-else', revision = revision + 1 WHERE id = ?`, other.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AssignTask(ctx, obj.ID, other.ID); !errors.Is(err, erp.Conflict) {
		t.Fatalf("assigning another owner's task = %v, want conflict", err)
	}
	after, err := f.svc.ListTasks(ctx, obj.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after[1].Owner != "someone-else" {
		t.Fatalf("conflicting assignment changed the owner: %+v", after[1])
	}

	foreign, err := f.svc.ListTasks(ctx, f.other.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AssignTask(ctx, obj.ID, foreign[0].ID); !errors.Is(err, erp.NotFound) {
		t.Fatalf("assigning another objective's task = %v, want not found", err)
	}
}

// UnreadMessages reads what read_messages without a cursor would, bounded,
// and leaves the cursor alone; MarkFetched advances it monotonically.
func TestUnreadMessagesAreBoundedAndOnlyMarkedFetchedExplicitly(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	var seqs []int64
	for i := range 3 {
		m, err := f.svc.PostHumanMessage(ctx, f.obj.ID, "codex-developer", fmt.Sprintf("note %d %s", i, strings.Repeat("x", 90)), fmt.Sprintf("k%d", i))
		if err != nil {
			t.Fatal(err)
		}
		seqs = append(seqs, m.Seq)
	}
	bodies := func(page core.MessagePage) []int64 {
		var out []int64
		for _, m := range page.Messages {
			out = append(out, m.Seq)
		}
		return out
	}
	read := func(maxBytes int) core.MessagePage {
		t.Helper()
		page, err := f.svc.UnreadMessages(ctx, f.codex, maxBytes)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}

	full := read(0)
	if !slices.Equal(bodies(full), seqs) || full.HasMore || full.NextAfter != seqs[2] {
		t.Fatalf("unread = %v has_more=%v next=%d", bodies(full), full.HasMore, full.NextAfter)
	}
	if again := read(0); !slices.Equal(bodies(again), seqs) {
		t.Fatalf("reading moved the cursor: %v", bodies(again))
	}

	bounded := read(250) // two bodies of ~97 bytes fit, the third does not
	if !slices.Equal(bodies(bounded), seqs[:2]) || !bounded.HasMore || bounded.NextAfter != seqs[1] {
		t.Fatalf("bounded = %v has_more=%v next=%d", bodies(bounded), bounded.HasMore, bounded.NextAfter)
	}

	if err := f.svc.MarkFetched(ctx, f.codex, bounded.NextAfter); err != nil {
		t.Fatal(err)
	}
	if rest := read(0); !slices.Equal(bodies(rest), seqs[2:]) {
		t.Fatalf("after mark = %v", bodies(rest))
	}
	for _, seq := range []int64{0, seqs[0]} { // zero is a no-op; the cursor never moves back
		if err := f.svc.MarkFetched(ctx, f.codex, seq); err != nil {
			t.Fatal(err)
		}
	}
	if rest := read(0); !slices.Equal(bodies(rest), seqs[2:]) {
		t.Fatalf("cursor moved back: %v", bodies(rest))
	}

	// The reviewer's inbox is its own: none of the assignee's messages.
	if page, err := f.svc.UnreadMessages(ctx, f.claude, 0); err != nil || len(page.Messages) != 0 {
		t.Fatalf("reviewer unread = %+v %v", page, err)
	}
}
