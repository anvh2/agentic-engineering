package delivery

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ErrInvalidPlan means a delivery plan cannot be built or does not hold.
var ErrInvalidPlan = errors.New("invalid delivery plan")

// PlanRepository is one changed repository bound to its reviewed snapshot.
type PlanRepository struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Path           string `json:"path"`
	BaseCommit     string `json:"baseCommit"`
	SnapshotCommit string `json:"snapshotCommit"`
	PatchSHA256    string `json:"patchSha256"`
	TargetBranch   string `json:"targetBranch"`
	DeliveryBranch string `json:"deliveryBranch"`
}

// Plan is the reviewed delivery of one attempt. Its Revision binds the
// Director's acceptance to exactly these snapshots and branches. Repositories
// are independent: each one delivers on its own.
type Plan struct {
	Policy Policy `json:"policy"`
	// Subject is the issue key and title that name the delivery commits and
	// pull requests.
	Subject      string           `json:"subject"`
	Repositories []PlanRepository `json:"repositories"`
	Revision     string           `json:"revision"`
}

// BuildPlan validates the attempt's changed repositories against the
// project's linked ones and fixes their order by path.
func BuildPlan(policy Policy, subject string, changed []PlanRepository, linked []string) (Plan, error) {
	if !policy.Valid() {
		return Plan{}, fmt.Errorf("%w: unknown policy %q", ErrInvalidPlan, policy)
	}
	seen := make(map[string]bool, len(changed))
	for _, repository := range changed {
		if repository.ID == "" || repository.Path == "" || seen[repository.ID] {
			return Plan{}, fmt.Errorf("%w: repositories need unique IDs and paths", ErrInvalidPlan)
		}
		if !slices.Contains(linked, repository.ID) {
			return Plan{}, fmt.Errorf("%w: repository %s is not linked to the project", ErrInvalidPlan, repository.Name)
		}
		seen[repository.ID] = true
	}
	plan := Plan{
		Policy:       policy,
		Subject:      strings.TrimSpace(subject),
		Repositories: slices.Clone(changed),
	}
	slices.SortFunc(plan.Repositories, func(a, b PlanRepository) int { return strings.Compare(a.Path, b.Path) })
	var err error
	plan.Revision, err = plan.revision()
	return plan, err
}

func (p Plan) revision() (string, error) {
	p.Revision = ""
	data, err := json.Marshal(p)
	if err != nil {
		return "", fmt.Errorf("encode delivery plan: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// Matches reports whether the plan still has the revision the Director reviewed.
func (p Plan) Matches(revision string) bool {
	return revision != "" && p.Revision == revision
}
