//go:build !agentmock

package agent

func NativeLaunchAllowed() error { return nil }
