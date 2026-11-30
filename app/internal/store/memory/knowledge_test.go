package memory

import (
	"context"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models/team"
)

func TestKnowledge(t *testing.T) {
	ctx := context.Background()
	s := NewKnowledge()
	roles := map[string]string{"Developer": "current"}
	if err := s.SaveRoles(ctx, roles, false); err != nil {
		t.Fatal(err)
	}
	roles["Developer"] = "mutated"
	if err := s.SaveRoles(ctx, map[string]string{"Developer": "old", "Reviewer": "review"}, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRoles(ctx, map[string]string{"Other": "ignored"}, true); err != nil {
		t.Fatal(err)
	}
	got, err := s.Roles(ctx)
	if err != nil || len(got) != 2 || got["Developer"] != "current" {
		t.Fatalf("unexpected roles: %v, %v", got, err)
	}
	got["Developer"] = "mutated"
	got, err = s.Roles(ctx)
	if err != nil || got["Developer"] != "current" {
		t.Fatalf("role mutation leaked: %v, %v", got, err)
	}
	for _, kind := range []string{"DOCUMENT", "DRAFT"} {
		if err := s.SaveGlobalKnowledge(ctx, kind, map[string]string{"guide": kind}, true); err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range []string{"DOCUMENT", "DRAFT"} {
		got, err := s.GlobalKnowledge(ctx, kind)
		if err != nil || got["guide"] != kind {
			t.Fatalf("unexpected knowledge: %v, %v", got, err)
		}
	}
}

func TestKnowledgeSourceAndSettings(t *testing.T) {
	ctx := context.Background()
	s := NewKnowledge()
	source := map[string]string{"root": "/current", "ref": "v1"}
	if err := s.SaveKnowledgeSource(ctx, source, false); err != nil {
		t.Fatal(err)
	}
	source["root"] = "/mutated"
	if err := s.SaveKnowledgeSource(ctx, map[string]string{"root": "/legacy"}, true); err != nil {
		t.Fatal(err)
	}
	got, err := s.KnowledgeSource(ctx)
	if err != nil || got["root"] != "/current" || got["ref"] != "v1" {
		t.Fatalf("unexpected source: %v, %v", got, err)
	}
	settings, err := s.DesktopSettings(ctx)
	if err != nil || settings.Currency != "USD" {
		t.Fatalf("unexpected defaults: %+v, %v", settings, err)
	}
	settings = team.DesktopSettings{Approval: true, BudgetCents: 1250, BudgetUSD: 99}
	if err := s.SaveDesktopSettings(ctx, settings, false); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveDesktopSettings(ctx, team.DesktopSettings{}, true); err != nil {
		t.Fatal(err)
	}
	settings, err = s.DesktopSettings(ctx)
	if err != nil || !settings.Approval || settings.BudgetCents != 1250 || settings.BudgetUSD != 12.5 || settings.Currency != "USD" {
		t.Fatalf("unexpected settings: %+v, %v", settings, err)
	}
}
