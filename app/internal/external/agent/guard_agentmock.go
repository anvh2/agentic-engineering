//go:build agentmock

package agent

import "errors"

var ErrMockBuild = errors.New("agentmock builds never start a native harness")

func NativeLaunchAllowed() error { return ErrMockBuild }
