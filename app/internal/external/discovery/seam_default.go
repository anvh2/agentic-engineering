//go:build !agentmock

package discovery

// Production builds always probe the real CLIs.
func mockStatus(string) (Status, bool) { return Status{}, false }

func mockModels(string) ([]ModelOption, bool) { return nil, false }
