package execution_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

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

func runIdentity(runs []executionapi.Turn) [][]string {
	out := make([][]string, 0, len(runs))
	for _, run := range runs {
		out = append(out, []string{strconv.FormatInt(run.ID, 10), string(run.Participant.Duty), strconv.FormatInt(run.Participant.AgentID, 10),
			run.Participant.Metadata.AgentName, string(run.Participant.Harness), run.Metadata.Launch.Model, run.Metadata.Launch.Effort,
			run.Metadata.Launch.LaunchProfile})
	}
	return out
}

func TestRunHistoryKeepsItsConfigurationWhenTheAgentChanges(t *testing.T) {
	fixtureOptions := execfixture.Options{
		AssigneeHarness: models.HarnessClaude,
		ReviewerHarness: models.HarnessCodex,
		AssigneeEffort:  "high",
		ReviewerEffort:  "xhigh",
		Languages:       []string{"go"},
		Description:     testCriteria,
	}
	f := execfixture.New(t, fixtureOptions)
	ctx := context.Background()
	assignee, reviewer := f.Assignee, f.Reviewer
	assignee.Model = "sonnet"
	if _, err := f.DB.SaveAgent(ctx, assignee); err != nil {
		t.Fatal(err)
	}
	view := runToReview(t, f)
	if len(view.Runs) != 2 {
		t.Fatalf("runs = %+v", view.Runs)
	}
	before := runRecords(t, f)
	identity := runIdentity(view.Runs)
	if len(before) != 2 || identity[0][2] != strconv.FormatInt(assignee.ID, 10) || identity[0][5] != "sonnet" || identity[0][6] != "high" ||
		identity[1][2] != strconv.FormatInt(reviewer.ID, 10) || identity[1][6] != "xhigh" {
		t.Fatalf("recorded runs = %v %v", before, identity)
	}
	activity, err := f.DB.AgentActivity(ctx)
	if err != nil || len(activity) != 2 {
		t.Fatalf("activity = %+v, %v", activity, err)
	}

	architect, err := f.DB.SaveRole(ctx, models.Role{Name: "Architect", Instructions: "Act as Architect.", Status: models.RoleStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []*models.Agent{&assignee, &reviewer} {
		p.Name, p.Username, p.RoleID = p.Name+" Renamed", p.Username+"x", architect
		p.Model, p.Effort, p.Metadata.Languages, p.Metadata.AssignedGroups = "opus", "low", []string{"typescript"}, []string{}
	}
	assignee.Harness, reviewer.Harness = models.HarnessCodex, models.HarnessClaude
	for _, agent := range []models.Agent{assignee, reviewer} {
		if _, err := f.DB.SaveAgent(ctx, agent); err != nil {
			t.Fatal(err)
		}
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
		now, err := f.DB.AgentActivity(ctx)
		if err != nil || !reflect.DeepEqual(now, activity) {
			t.Fatalf("%s: activity = %+v, %v; want %+v", stage, now, err, activity)
		}
	}
	for _, id := range []int64{assignee.ID, reviewer.ID} {
		if err := f.DB.DeleteAgent(ctx, id); !errors.Is(err, store.ErrAgentReferenced) {
			t.Fatalf("delete %d: %v", id, err)
		}
	}
	if _, err := f.Service.Accept(ctx, f.IssueID, "verified"); err != nil {
		t.Fatal(err)
	}
	if f.View(t).Phase != models.ExecutionPhaseAccepted || f.View(t).Runs[0].Participant.Duty != models.DutyAssignee {
		t.Fatal("acceptance after the agents changed")
	}
}
