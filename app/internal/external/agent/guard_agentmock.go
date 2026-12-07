//go:build agentmock

package agent

import "errors"

// ErrMockBuild refuses a native launch in a build made for acceptance runs.
var ErrMockBuild = errors.New("agentmock builds never start a native harness")

// NativeLaunchAllowed refuses every launch, whatever path or configuration the
// caller holds, so a missed seam fails instead of spending provider quota.
func NativeLaunchAllowed() error { return ErrMockBuild }
