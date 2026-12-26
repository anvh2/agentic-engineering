package workflow

import (
	"cmp"
	"strconv"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

// launchEvidence is the attribute set of the launch.effective span event: what
// Antra changed in this native session, and how many saved skill exclusions
// the harness cannot enforce.
//
// Telemetry metadata admits only identifier characters. A launch fingerprint
// joins its parts with "+", which is the session identity the pool and resume
// compare, so it stays as it is and the event carries the same parts joined
// with ",". The mapping is one to one because no part contains a comma.
func launchEvidence(launch agent.LaunchConfig) map[string]string {
	evidence := map[string]string{
		"launch_fingerprint": strings.ReplaceAll(launch.Fingerprint(), "+", ","),
		"isolation":          cmp.Or(launch.Isolation, "NATIVE_DEFAULTS"),
	}
	if len(launch.UnenforcedSkills) > 0 {
		evidence["unenforced_skill_exclusions"] = strconv.Itoa(len(launch.UnenforcedSkills))
	}
	return evidence
}
