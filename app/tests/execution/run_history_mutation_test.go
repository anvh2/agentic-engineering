package execution_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"

	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// runRecords is everything stored about who ran each turn and how: the
// participant, its session and the immutable launch of the run. Agent rows,
// which the Director edits, are deliberately not part of it.
func runRecords(t *testing.T, f *execfixture.Fixture) []string {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(f.Dir, "runtime.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	rows, err := db.Query(`SELECT json_array(t.id, p.agent_id, p.username, p.agent_name, p.agent, p.role, p.model,
		p.knowledge_root, p.languages, p.assigned, p.duty, se.binary_path, se.binary_version, se.workdir,
		se.context_digest, t.launch)
		FROM execution_turns t JOIN execution_sessions se ON se.id = t.session_id JOIN execution_participants p ON p.id = se.participant_id
		WHERE t.attempt_id IS NOT NULL ORDER BY t.started_at, t.id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Error(err)
		}
	}()
	var records []string
	for rows.Next() {
		var record string
		if err := rows.Scan(&record); err != nil {
			t.Fatal(err)
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return records
}

// runIdentity is the attribution and configuration the execution view shows for
// each run.
func runIdentity(runs []workflowapi.Run) [][]string {
	out := make([][]string, 0, len(runs))
	for _, run := range runs {
		out = append(out, []string{run.TurnID, string(run.Duty), run.AgentID, run.AgentName, run.Harness,
			run.RequestedModel, run.ConfiguredEffort, run.RequestedEffort, run.BinaryVersion, string(run.NativeProfile)})
	}
	return out
}

// Editing, renaming, re-rolling and re-harnessing both agents after their runs
// changes nothing recorded about those runs, before or after a restart, and the
// runs stay attributed to the same agents. agent_run_snapshots used to copy
// this record; its sources are never updated.
func TestRunHistoryKeepsItsConfigurationWhenTheAgentChanges(t *testing.T) {
	fixtureOptions := execfixture.Options{
		AssigneeHarness: team.HarnessClaude,
		ReviewerHarness: team.HarnessCodex,
		AssigneeEffort:  "high",
		ReviewerEffort:  "xhigh",
		Languages:       []string{"go"},
		Description:     testCriteria,
	}
	f := execfixture.New(t, fixtureOptions)
	ctx := context.Background()
	assignee, reviewer := f.Assignee, f.Reviewer
	assignee.Model = "sonnet"
	if err := f.DB.SaveTeamAgents(ctx, []teamapi.Profile{assignee}); err != nil {
		t.Fatal(err)
	}
	view := runToReview(t, f)
	if len(view.Runs) != 2 {
		t.Fatalf("runs = %+v", view.Runs)
	}
	before := runRecords(t, f)
	identity := runIdentity(view.Runs)
	if len(before) != 2 || identity[0][2] != assignee.ID || identity[0][5] != "sonnet" || identity[0][6] != "high" ||
		identity[1][2] != reviewer.ID || identity[1][6] != "xhigh" {
		t.Fatalf("recorded runs = %v %v", before, identity)
	}
	activity, err := f.DB.TeamAgentActivity(ctx)
	if err != nil || len(activity) != 2 {
		t.Fatalf("activity = %+v, %v", activity, err)
	}

	for _, p := range []*teamapi.Profile{&assignee, &reviewer} {
		p.Name, p.Username, p.Role = p.Name+" Renamed", p.Username+"x", "Architect"
		p.Model, p.Effort, p.Languages, p.AssignedGroups = "opus", "low", []string{"typescript"}, []string{}
	}
	assignee.Harness, reviewer.Harness = team.HarnessCodex, team.HarnessClaude
	if err := f.DB.SaveTeamAgents(ctx, []teamapi.Profile{assignee, reviewer}); err != nil {
		t.Fatal(err)
	}
	for _, stage := range []string{"after the agents changed", "after restart"} {
		if stage == "after restart" {
			f.Restart(t)
		}
		if after := runRecords(t, f); !reflect.DeepEqual(after, before) {
			t.Fatalf("%s: run records changed:\n%v\n%v", stage, before, after)
		}
		if got := runIdentity(f.View(t).Runs); !reflect.DeepEqual(got, identity) {
			t.Fatalf("%s: run identity changed:\n%v\n%v", stage, identity, got)
		}
		now, err := f.DB.TeamAgentActivity(ctx)
		if err != nil || !reflect.DeepEqual(now, activity) {
			t.Fatalf("%s: activity = %+v, %v; want %+v", stage, now, err, activity)
		}
	}
	// The agents' history keeps them from being deleted.
	for _, id := range []string{assignee.ID, reviewer.ID} {
		if err := f.DB.DeleteTeamAgent(ctx, id); err != store.ErrAgentReferenced {
			t.Fatalf("delete %s: %v", id, err)
		}
	}
	if _, err := f.Service.Accept(ctx, f.IssueID, "verified"); err != nil {
		t.Fatal(err)
	}
	if f.View(t).Phase != workflowapi.PhaseAccepted || f.View(t).Runs[0].Duty != runtimemodel.DutyAssignee {
		t.Fatal("acceptance after the agents changed")
	}
}
