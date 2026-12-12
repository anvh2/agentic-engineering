package workflow

import (
	"fmt"
	"slices"
)

var phaseTransitions = map[Phase][]Phase{
	"": {PhasePreparing},
	PhasePreparing: {
		PhaseImplementing,
		PhaseReviewing,
		PhaseRevising,
		PhaseResponding,
		PhaseInReview,
		PhaseStopping,
		PhaseStopped,
		PhaseFailed,
	},
	PhaseImplementing: {
		PhaseImplementing,
		PhaseReviewing,
		PhaseRevising,
		PhaseResponding,
		PhaseInReview,
		PhaseStopping,
		PhaseStopped,
		PhaseFailed,
	},
	PhaseReviewing: {
		PhaseImplementing,
		PhaseReviewing,
		PhaseRevising,
		PhaseResponding,
		PhaseInReview,
		PhaseStopping,
		PhaseStopped,
		PhaseFailed,
	},
	PhaseRevising: {
		PhaseImplementing,
		PhaseReviewing,
		PhaseRevising,
		PhaseResponding,
		PhaseInReview,
		PhaseStopping,
		PhaseStopped,
		PhaseFailed,
	},
	PhaseResponding: {
		PhaseImplementing,
		PhaseReviewing,
		PhaseRevising,
		PhaseResponding,
		PhaseInReview,
		PhaseStopping,
		PhaseStopped,
		PhaseFailed,
	},
	PhaseStopping:    {PhaseStopped, PhaseFailed},
	PhaseInReview:    {PhaseResponding, PhaseAccepting, PhaseStopped, PhaseFailed},
	PhaseAccepting:   {PhaseAccepted, PhaseFailed, PhaseInReview},
	PhaseFailed:      {PhasePreparing, PhaseStopped},
	PhaseStopped:     {PhasePreparing},
	PhaseInterrupted: {PhasePreparing, PhaseStopped},
}

func (p Phase) canTransition(next Phase) bool {
	if next == PhaseInterrupted {
		return p == PhasePreparing || p == PhaseImplementing || p == PhaseReviewing ||
			p == PhaseRevising || p == PhaseResponding || p == PhaseStopping
	}
	return slices.Contains(phaseTransitions[p], next) || (p == PhasePreparing && next == p)
}

// transition is the single phase writer. Callers hold Service.mu and have
// checked the requested action and run ownership. A violation is a code bug.
func (e *execution) transition(phase Phase, detail string) {
	if !e.view.Phase.canTransition(phase) {
		panic(fmt.Sprintf("invalid issue phase transition %s to %s", e.view.Phase, phase))
	}
	e.view.Phase, e.view.Detail = phase, detail
}
