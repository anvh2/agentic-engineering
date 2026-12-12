package delivery

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// ErrInvalidPlan means a delivery plan cannot be built or does not hold.
var ErrInvalidPlan = errors.New("invalid delivery plan")

// GateKind is one kind of dependency gate. The kinds are separate on purpose:
// merging upstream, publishing its package and the version being resolvable
// by the downstream repository happen at different times and fail separately.
type GateKind string

const (
	// UpstreamMerge passes when the upstream repository's delivery completed.
	UpstreamMerge GateKind = "UPSTREAM_MERGE"
	// PackagePublished passes when the upstream release exists at its origin.
	PackagePublished GateKind = "PACKAGE_PUBLISHED"
	// VersionAvailable passes when the downstream repository can resolve the
	// upstream version.
	VersionAvailable GateKind = "VERSION_AVAILABLE"
)

// Valid reports whether the kind is declared.
func (k GateKind) Valid() bool {
	return k == UpstreamMerge || k == PackagePublished || k == VersionAvailable
}

// Package reports whether the kind needs a module and version to check.
func (k GateKind) Package() bool { return k == PackagePublished || k == VersionAvailable }

// GateStatus is the state of one dependency gate.
type GateStatus string

const (
	// GatePending waits for its condition.
	GatePending GateStatus = "PENDING"
	// GatePassed was observed to hold.
	GatePassed GateStatus = "PASSED"
	// GateBlocked can no longer pass without recovery of the upstream.
	GateBlocked GateStatus = "BLOCKED"
	// GateNotRequired does not apply under the selected policy.
	GateNotRequired GateStatus = "NOT_REQUIRED"
)

// Valid reports whether the status is declared.
func (s GateStatus) Valid() bool {
	return s == GatePending || s == GatePassed || s == GateBlocked || s == GateNotRequired
}

// Dependency is a project's declaration that Downstream builds on Upstream.
// Both are project repository IDs.
type Dependency struct {
	Upstream   string     `json:"upstream"`
	Downstream string     `json:"downstream"`
	Kinds      []GateKind `json:"kinds"`
	// Module and Version name the upstream Go module version the downstream
	// reviewed change consumes. They are required by the package gates and are
	// never rewritten by the runtime.
	Module  string `json:"module"`
	Version string `json:"version"`
}

// identifier keeps values that reach a command line free of flags and spaces.
var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._~/+@-]{0,199}$`)

// Normalize validates the declaration and returns it with UPSTREAM_MERGE first
// and every kind listed once.
func (d Dependency) Normalize() (Dependency, error) {
	if strings.TrimSpace(d.Upstream) == "" || strings.TrimSpace(d.Downstream) == "" {
		return d, fmt.Errorf("%w: a dependency names an upstream and a downstream repository", ErrInvalidPlan)
	}
	if d.Upstream == d.Downstream {
		return d, fmt.Errorf("%w: repository %s cannot depend on itself", ErrInvalidPlan, d.Upstream)
	}
	kinds := []GateKind{UpstreamMerge}
	for _, kind := range d.Kinds {
		if !kind.Valid() {
			return d, fmt.Errorf("%w: unknown gate kind %q", ErrInvalidPlan, kind)
		}
		if !slices.Contains(kinds, kind) {
			kinds = append(kinds, kind)
		}
	}
	slices.SortStableFunc(kinds, func(a, b GateKind) int { return gateOrder(a) - gateOrder(b) })
	d.Kinds = kinds
	for _, kind := range kinds {
		if !kind.Package() {
			continue
		}
		if !identifier.MatchString(d.Module) || !identifier.MatchString(d.Version) {
			return d, fmt.Errorf("%w: gate %s needs a module and version", ErrInvalidPlan, kind)
		}
	}
	return d, nil
}

func gateOrder(kind GateKind) int {
	switch kind {
	case UpstreamMerge:
		return 0
	case PackagePublished:
		return 1
	default:
		return 2
	}
}

// Repository is one changed repository bound to its reviewed snapshot.
type Repository struct {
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
// Director's acceptance to exactly these snapshots, branches and gates.
type Plan struct {
	Policy Policy `json:"policy"`
	// Subject is the issue key and title that name the delivery commits and
	// pull requests.
	Subject      string       `json:"subject"`
	Repositories []Repository `json:"repositories"`
	Dependencies []Dependency `json:"dependencies"`
	// Stages groups repository IDs into dependency levels. Repositories of one
	// stage are independent and deliver in parallel.
	Stages   [][]string `json:"stages"`
	Revision string     `json:"revision"`
}

// BuildPlan validates the project's declared dependencies against its linked
// repositories and the attempt's changed repositories.
//
// Unknown references, self references, duplicate declarations and cycles are
// rejected over the whole declaration, so a broken project configuration never
// depends on which repositories one attempt happened to change. Declarations
// that touch an unchanged repository do not take part in this plan.
func BuildPlan(policy Policy, subject string, changed []Repository, linked []string, declared []Dependency) (Plan, error) {
	if !policy.Valid() {
		return Plan{}, fmt.Errorf("%w: unknown policy %q", ErrInvalidPlan, policy)
	}
	changedByID := make(map[string]Repository, len(changed))
	for _, repository := range changed {
		if repository.ID == "" || repository.Path == "" || changedByID[repository.ID].ID != "" {
			return Plan{}, fmt.Errorf("%w: repositories need unique IDs and paths", ErrInvalidPlan)
		}
		if !slices.Contains(linked, repository.ID) {
			return Plan{}, fmt.Errorf("%w: repository %s is not linked to the project", ErrInvalidPlan, repository.Name)
		}
		changedByID[repository.ID] = repository
	}
	dependencies, err := normalizeAll(declared, linked)
	if err != nil {
		return Plan{}, err
	}
	if _, err := levels(linked, dependencies); err != nil {
		return Plan{}, err
	}
	plan := Plan{
		Policy:       policy,
		Subject:      strings.TrimSpace(subject),
		Repositories: slices.Clone(changed),
		Dependencies: []Dependency{},
	}
	slices.SortFunc(plan.Repositories, func(a, b Repository) int { return strings.Compare(a.Path, b.Path) })
	ids := make([]string, 0, len(changed))
	for _, repository := range plan.Repositories {
		ids = append(ids, repository.ID)
	}
	for _, dependency := range dependencies {
		if changedByID[dependency.Upstream].ID != "" && changedByID[dependency.Downstream].ID != "" {
			plan.Dependencies = append(plan.Dependencies, dependency)
		}
	}
	plan.Stages, err = levels(ids, plan.Dependencies)
	if err != nil {
		return Plan{}, err
	}
	plan.Stages = orderStages(plan.Stages, changedByID)
	plan.Revision, err = plan.revision()
	return plan, err
}

// ValidateDependencies checks a project's declaration as BuildPlan will at
// delivery time: every repository is linked, no repository depends on itself
// or on the same upstream twice, and there is no cycle. A project whose
// declaration fails here could never deliver, so it is refused when saved.
func ValidateDependencies(declared []Dependency, linked []string) error {
	dependencies, err := normalizeAll(declared, linked)
	if err != nil {
		return err
	}
	_, err = levels(linked, dependencies)
	return err
}

func normalizeAll(declared []Dependency, linked []string) ([]Dependency, error) {
	result := make([]Dependency, 0, len(declared))
	seen := make(map[[2]string]bool, len(declared))
	for _, dependency := range declared {
		normal, err := dependency.Normalize()
		if err != nil {
			return nil, err
		}
		for _, id := range []string{normal.Upstream, normal.Downstream} {
			if !slices.Contains(linked, id) {
				return nil, fmt.Errorf("%w: dependency references repository %s, which is not linked to the project", ErrInvalidPlan, id)
			}
		}
		key := [2]string{normal.Upstream, normal.Downstream}
		if seen[key] {
			return nil, fmt.Errorf("%w: repository %s depends on %s more than once", ErrInvalidPlan, normal.Downstream, normal.Upstream)
		}
		seen[key] = true
		result = append(result, normal)
	}
	slices.SortFunc(result, func(a, b Dependency) int {
		return strings.Compare(a.Upstream+"\x00"+a.Downstream, b.Upstream+"\x00"+b.Downstream)
	})
	return result, nil
}

// levels is a layered topological order: a node sits one level after its
// deepest upstream. Nodes of a level are sorted, so equal input gives equal
// stages. A remaining node means a cycle.
func levels(nodes []string, dependencies []Dependency) ([][]string, error) {
	upstreams := make(map[string][]string, len(nodes))
	for _, dependency := range dependencies {
		upstreams[dependency.Downstream] = append(upstreams[dependency.Downstream], dependency.Upstream)
	}
	remaining := slices.Clone(nodes)
	slices.Sort(remaining)
	remaining = slices.Compact(remaining)
	done := make(map[string]bool, len(remaining))
	stages := [][]string{}
	for len(remaining) > 0 {
		var stage, rest []string
		for _, node := range remaining {
			ready := true
			for _, upstream := range upstreams[node] {
				if !done[upstream] && slices.Contains(nodes, upstream) {
					ready = false
				}
			}
			if ready {
				stage = append(stage, node)
			} else {
				rest = append(rest, node)
			}
		}
		if len(stage) == 0 {
			return nil, fmt.Errorf("%w: dependencies form a cycle through %s", ErrInvalidPlan, strings.Join(rest, ", "))
		}
		for _, node := range stage {
			done[node] = true
		}
		stages = append(stages, stage)
		remaining = rest
	}
	return stages, nil
}

// orderStages sorts every stage by repository path, the order shown to the
// Director and used when stages are scheduled.
func orderStages(stages [][]string, repositories map[string]Repository) [][]string {
	for _, stage := range stages {
		slices.SortFunc(stage, func(a, b string) int { return strings.Compare(repositories[a].Path, repositories[b].Path) })
	}
	return stages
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

// Stage returns the index of the stage holding the repository, or -1.
func (p Plan) Stage(repositoryID string) int {
	for index, stage := range p.Stages {
		if slices.Contains(stage, repositoryID) {
			return index
		}
	}
	return -1
}
