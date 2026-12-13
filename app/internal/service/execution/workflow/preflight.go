package workflow

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/discovery"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/environment"

	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
)

// preflightTools verifies the environment each participant finds in the worktrees. A
// failed requirement returns a *environment.PreflightError naming the repository; what
// merely may get in the way is recorded as a warning.
func (s *Service) preflightTools(ctx context.Context, e *execution) error {
	searchPath := agent.ResolvedPATH()
	if e.projectSnapshot != nil {
		notes, err := environment.CheckProjectTools(e.projectSnapshot.Tools, searchPath)
		s.mu.Lock()
		for _, note := range notes {
			s.recordLocked(e, "preflight", "Runtime", note)
		}
		s.mu.Unlock()
		if err != nil {
			return err
		}
	}
	for _, p := range []*participant{&e.assignee, &e.reviewer} {
		if err := s.preflightParticipant(ctx, e, p); err != nil {
			return err
		}
	}
	return nil
}

// preflightParticipant checks the worktrees of one agent with the PATH that
// agent's harness resolves tools from. The assignee and the reviewer can run
// different toolchains from the same machine, so each is verified on its own.
func (s *Service) preflightParticipant(ctx context.Context, e *execution, p *participant) error {
	product := agent.Kind(p.profile.Harness).Label()
	label := fmt.Sprintf("%s (%s, %s)", p.profile.Name, p.profile.Role, product)
	// An unsupported configuration is refused before any native process starts,
	// with the values the harness accepts, never left to fail inside a turn.
	if err := team.ValidateEffort(p.profile.Harness, p.profile.Effort); err != nil {
		failure := runtimeapi.NewPreflightError(nil, runtimeapi.CodeUnsupportedEffort, "agent.effort", "a reasoning effort "+product+" accepts", "",
			err.Error(), "Change the agent's reasoning effort in Team, or clear it to use the native default, then retry.")
		failure.Agent = runtimeapi.Sanitize(label)
		return failure
	}
	// The role's saved launch preferences are resolved as its turns resolve
	// them, so an override the harness cannot enforce fails here, before any
	// agent works, instead of at that role's first turn. Whether an override
	// is enforceable does not depend on the runtime profile, so the settings
	// are not read again here.
	if _, err := s.launcher.Config(ctx, p.profile, harnessKind(p.profile.Harness), configuration.NativeProfileNative); err != nil {
		return err
	}
	searchPath, probeErr := agent.HarnessSearchPath(ctx, harnessKind(p.profile.Harness), s.probeTimeout)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if probeErr != nil {
		// The application PATH says nothing about the environment this harness
		// resolves tools in (AEP-07), so a failed probe is a failed check, not a
		// reason to approve the worktree against a different PATH.
		failure := runtimeapi.NewPreflightError(nil, runtimeapi.CodeHarnessPathUnknown, "harness.path", "a verified tool search path for "+product, "",
			"the "+product+" harness PATH could not be probed: "+probeErr.Error(),
			"Fix the login shell so it starts cleanly, or retry; the application PATH is not accepted as evidence for this harness.")
		failure.Agent = runtimeapi.Sanitize(label)
		return failure
	}
	for _, checkout := range e.checkouts {
		err := environment.Check(ctx, checkout.Dir, searchPath, s.probeTimeout)
		failure := runtimeapi.AsPreflightError(err)
		if failure != nil && failure.Repository == "" {
			failure.Repository = runtimeapi.Sanitize(checkout.Repository.Name)
		}
		if failure != nil {
			failure.Agent = runtimeapi.Sanitize(label)
		}
		if err != nil {
			return err
		}
		home, _ := os.UserHomeDir()
		warnings := append(environment.Warnings(checkout.Dir, searchPath), environment.InstructionWarnings(checkout.Dir, home)...)
		if len(warnings) == 0 {
			continue
		}
		s.mu.Lock()
		s.recordLocked(e, "preflight", "Runtime", label+": "+checkout.Repository.Name+": "+strings.Join(warnings, "; "))
		s.mu.Unlock()
	}
	p.searchPath = searchPath
	return nil
}

// harnessKind maps a Team harness name to the native harness it runs.
func harnessKind(harness string) agent.Kind {
	if strings.EqualFold(harness, string(agent.Codex)) {
		return agent.Codex
	}
	return agent.Claude
}

// recordModelRejection tells the Director which models the account offers.
func (s *Service) recordModelRejection(e *execution, p *participant, err error) {
	var unavailable *discovery.ModelUnavailableError
	if !errors.As(err, &unavailable) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recordLocked(e, "preflight", "Runtime", p.profile.Name+": "+unavailable.Error())
}
