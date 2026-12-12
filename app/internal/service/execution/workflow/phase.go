package workflow

import (
	"fmt"
	"slices"

	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
)

var phaseTransitions = map[workflowapi.Phase][]workflowapi.Phase{
	"": {workflowapi.PhasePreparing},
	workflowapi.PhasePreparing: {
		workflowapi.PhaseImplementing,
		workflowapi.PhaseReviewing,
		workflowapi.PhaseRevising,
		workflowapi.PhaseResponding,
		workflowapi.PhaseInReview,
		workflowapi.PhaseStopping,
		workflowapi.PhaseStopped,
		workflowapi.PhaseFailed,
	},
	workflowapi.PhaseImplementing: {
		workflowapi.PhaseImplementing,
		workflowapi.PhaseReviewing,
		workflowapi.PhaseRevising,
		workflowapi.PhaseResponding,
		workflowapi.PhaseInReview,
		workflowapi.PhaseStopping,
		workflowapi.PhaseStopped,
		workflowapi.PhaseFailed,
	},
	workflowapi.PhaseReviewing: {
		workflowapi.PhaseImplementing,
		workflowapi.PhaseReviewing,
		workflowapi.PhaseRevising,
		workflowapi.PhaseResponding,
		workflowapi.PhaseInReview,
		workflowapi.PhaseStopping,
		workflowapi.PhaseStopped,
		workflowapi.PhaseFailed,
	},
	workflowapi.PhaseRevising: {
		workflowapi.PhaseImplementing,
		workflowapi.PhaseReviewing,
		workflowapi.PhaseRevising,
		workflowapi.PhaseResponding,
		workflowapi.PhaseInReview,
		workflowapi.PhaseStopping,
		workflowapi.PhaseStopped,
		workflowapi.PhaseFailed,
	},
	workflowapi.PhaseResponding: {
		workflowapi.PhaseImplementing,
		workflowapi.PhaseReviewing,
		workflowapi.PhaseRevising,
		workflowapi.PhaseResponding,
		workflowapi.PhaseInReview,
		workflowapi.PhaseStopping,
		workflowapi.PhaseStopped,
		workflowapi.PhaseFailed,
	},
	workflowapi.PhaseStopping:    {workflowapi.PhaseStopped, workflowapi.PhaseFailed},
	workflowapi.PhaseInReview:    {workflowapi.PhaseResponding, workflowapi.PhaseAccepting, workflowapi.PhaseStopped, workflowapi.PhaseFailed},
	workflowapi.PhaseAccepting:   {workflowapi.PhaseAccepted, workflowapi.PhaseFailed, workflowapi.PhaseInReview},
	workflowapi.PhaseFailed:      {workflowapi.PhasePreparing, workflowapi.PhaseStopped},
	workflowapi.PhaseStopped:     {workflowapi.PhasePreparing},
	workflowapi.PhaseInterrupted: {workflowapi.PhasePreparing, workflowapi.PhaseStopped},
}

func canTransition(from, to workflowapi.Phase) bool {
	if to == workflowapi.PhaseInterrupted {
		return from == workflowapi.PhasePreparing || from == workflowapi.PhaseImplementing || from == workflowapi.PhaseReviewing ||
			from == workflowapi.PhaseRevising || from == workflowapi.PhaseResponding || from == workflowapi.PhaseStopping
	}
	return slices.Contains(phaseTransitions[from], to) || (from == workflowapi.PhasePreparing && to == from)
}

// transition is the single phase writer. Callers hold Service.mu and have
// checked the requested action and run ownership. A violation is a code bug.
func (e *execution) transition(phase workflowapi.Phase, detail string) {
	if !canTransition(e.view.Phase, phase) {
		panic(fmt.Sprintf("invalid issue phase transition %s to %s", e.view.Phase, phase))
	}
	e.view.Phase, e.view.Detail = phase, detail
}
