package delivery

import (
	"context"
	"fmt"
	"time"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
)

// evaluateGates recomputes the dependency gates of a group. Upstream merge,
// package publication and version availability are separate gates: a package
// gate is only asked once the upstream merge has passed, and a gate that
// passed never regresses. It reports whether any gate changed.
func (s *Service) evaluateGates(ctx context.Context, g delivery.Group, force bool) (bool, error) {
	logger := s.log.WithName("Service.evaluateGates").WithValues("group", g.UID)
	changed := false
	merged := make(map[string]bool) // downstream UID + upstream UID: the upstream merge gate passed
	for _, downstream := range g.Repositories {
		if downstream.Status == delivery.Completed {
			continue
		}
		for _, gate := range downstream.Gates {
			key := downstream.UID + "\x00" + gate.UpstreamUID
			if gate.Status == delivery.GateNotRequired {
				continue
			}
			if gate.Status == delivery.GatePassed {
				merged[key] = merged[key] || gate.Kind == delivery.UpstreamMerge
				continue
			}
			status, detail := s.gateState(ctx, g, downstream, gate, merged[key], force)
			if gate.Kind == delivery.UpstreamMerge && status == delivery.GatePassed {
				merged[key] = true
			}
			if status == gate.Status && detail == gate.Detail {
				continue
			}
			change := delivery.GateChange{
				DownstreamUID: downstream.UID,
				UpstreamUID:   gate.UpstreamUID,
				Kind:          gate.Kind,
				Status:        status,
				Detail:        detail,
			}
			if status != gate.Status {
				change.Event = &delivery.Event{
					Kind:    "GATE_" + string(status),
					Actor:   delivery.ActorRuntime,
					Summary: fmt.Sprintf("%s for %s: %s.", gateLabel(g.Policy, gate.Kind, gate.Module, gate.Version), downstream.Path, gateOutcome(status, detail)),
				}
			}
			if err := s.store.ChangeGate(ctx, change); err != nil {
				logger.Error(err, "Store.ChangeGate", "repository", downstream.Path, "kind", gate.Kind)
				return changed, err
			}
			changed = true
		}
	}
	if changed {
		s.notify(g.IssueUID)
	}
	return changed, nil
}

func gateOutcome(status delivery.GateStatus, detail string) string {
	switch status {
	case delivery.GatePassed:
		return "passed"
	case delivery.GateBlocked:
		return "blocked. " + detail
	default:
		if detail != "" {
			return "waiting. " + detail
		}
		return "waiting"
	}
}

// gateState decides one gate from what is observable now.
func (s *Service) gateState(ctx context.Context, g delivery.Group, downstream delivery.RepositoryDelivery, gate delivery.Gate, upstreamMerged, force bool) (delivery.GateStatus, string) {
	logger := s.log.WithName("Service.gateState").WithValues("repository", downstream.Path, "kind", gate.Kind)
	upstream, ok := g.RepositoryByUID(gate.UpstreamUID)
	if !ok {
		return delivery.GateBlocked, "The upstream repository is not part of this delivery."
	}
	if gate.Kind == delivery.UpstreamMerge {
		switch upstream.Status {
		case delivery.Completed:
			return delivery.GatePassed, ""
		case delivery.Failed:
			return delivery.GateBlocked, "Upstream " + upstream.Path + " failed."
		default:
			return delivery.GatePending, ""
		}
	}
	if !upstreamMerged {
		return delivery.GatePending, "Waits for the upstream merge."
	}
	if !force && s.recentlyChecked(gate) {
		return gate.Status, gate.Detail
	}
	var available bool
	var err error
	if gate.Kind == delivery.PackagePublished {
		available, err = s.published(ctx, upstream.Path, gate.Version)
	} else {
		available, err = s.registry.Available(ctx, downstream.Path, gate.Module, gate.Version)
	}
	if err != nil {
		logger.Error(err, "Registry", "module", gate.Module, "version", gate.Version)
		return delivery.GatePending, "Could not check yet: " + sanitize(err)
	}
	if available {
		return delivery.GatePassed, ""
	}
	if gate.Kind == delivery.PackagePublished {
		return delivery.GatePending, "Not yet published."
	}
	return delivery.GatePending, "Not yet available."
}

// recentlyChecked keeps the poller from asking the registry on every pass.
func (s *Service) recentlyChecked(gate delivery.Gate) bool {
	if gate.CheckedAt == "" {
		return false
	}
	at, err := time.Parse(time.RFC3339Nano, gate.CheckedAt)
	if err != nil {
		return false
	}
	// A time ahead of the clock proves nothing about how recent the check is.
	age := s.now().Sub(at)
	return age >= 0 && age < s.interval/2
}

// resumeWaiting returns a repository that waited for a failed upstream to the
// queue once that upstream is no longer failed. It reports whether it did.
func (s *Service) resumeWaiting(ctx context.Context, g delivery.Group) (bool, error) {
	resumed := false
	for _, repository := range g.Repositories {
		if repository.Status != delivery.Blocked || repository.Recovery.Class != delivery.RecoveryWaiting {
			continue
		}
		if _, failedUpstream := upstreamWait(repository); failedUpstream != "" {
			continue
		}
		unlock := s.lockRepository(repository.UID)
		set := delivery.Fields{Recovery: &delivery.Recovery{Class: delivery.RecoveryNone}}
		_, err := s.move(ctx, g, repository, delivery.Pending, set, delivery.Event{
			Kind:    "RESUMED",
			Actor:   delivery.ActorRuntime,
			Summary: "The upstream repository recovered. Delivery resumes.",
		})
		unlock()
		if err != nil {
			return resumed, err
		}
		resumed = true
	}
	return resumed, nil
}

// published reports whether the upstream release exists at its origin: the
// version is a tag on the upstream repository's remote.
func (s *Service) published(ctx context.Context, upstreamDir, version string) (bool, error) {
	target, err := s.git.TargetBranch(ctx, upstreamDir)
	if err != nil {
		return false, fmt.Errorf("find the upstream target branch: %w", err)
	}
	origin, err := s.git.ResolveRemote(ctx, upstreamDir, target)
	if err != nil {
		return false, fmt.Errorf("find the upstream remote: %w", err)
	}
	commit, err := s.git.RemoteRef(ctx, upstreamDir, origin, "refs/tags/"+version)
	if err != nil {
		return false, fmt.Errorf("read the release tag: %w", err)
	}
	return commit != "", nil
}
