package execution_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
	working "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// D-05: a project save that declares dependencies delivery could never order
// is refused with the reason, and nothing of it is persisted.
func TestProjectSaveRefusesDependenciesThatCouldNeverDeliver(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	projects, err := f.Service.Projects(ctx, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	var project working.Project
	for _, p := range projects {
		if len(p.Repositories) >= 2 {
			project = p
		}
	}
	if project.ID == "" {
		t.Fatal("the fixture has no project with two repositories")
	}
	a, b := project.Repositories[0].ID, project.Repositories[1].ID
	edge := func(up, down string) delivery.Dependency {
		return delivery.Dependency{Upstream: up, Downstream: down, Kinds: []delivery.GateKind{delivery.UpstreamMerge}}
	}
	saved := func() []delivery.Dependency {
		t.Helper()
		current, err := f.Service.Projects(ctx, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range current {
			if p.ID == project.ID {
				return p.DeliveryDependencies
			}
		}
		t.Fatal("project disappeared")
		return nil
	}

	for name, c := range map[string]struct {
		declared []delivery.Dependency
		want     string
	}{
		"cycle":   {[]delivery.Dependency{edge(a, b), edge(b, a)}, "cycle through"},
		"unknown": {[]delivery.Dependency{edge(a, "ghost")}, "ghost, which is not linked"},
	} {
		submitted := project
		submitted.DeliveryDependencies = c.declared
		_, err := f.Service.Projects(ctx, []working.Project{submitted}, false)
		if !errors.Is(err, erp.DeliveryInvalid) || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), project.Name) {
			t.Errorf("%s: got %v, want DeliveryInvalid naming the project and %q", name, err, c.want)
		}
		if got := saved(); len(got) != 0 {
			t.Errorf("%s: refused dependencies were persisted: %+v", name, got)
		}
	}

	valid := project
	valid.DeliveryDependencies = []delivery.Dependency{edge(a, b)}
	if _, err := f.Service.Projects(ctx, []working.Project{valid}, false); err != nil {
		t.Fatalf("a valid dependency was refused: %v", err)
	}
	if got := saved(); len(got) != 1 || got[0].Upstream != a || got[0].Downstream != b {
		t.Fatalf("valid dependency persisted as %+v", got)
	}
}
