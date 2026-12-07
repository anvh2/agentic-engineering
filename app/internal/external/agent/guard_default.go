//go:build !agentmock

package agent

// NativeLaunchAllowed reports whether this build may start a native harness, an
// ACP adapter or anything that runs one. Every such launch site calls it first.
func NativeLaunchAllowed() error { return nil }
