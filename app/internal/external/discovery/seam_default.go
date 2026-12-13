//go:build !agentmock

package discovery

func mockStatus(string) (Status, bool) { return Status{}, false }

func mockModels(string) ([]ModelOption, bool) { return nil, false }
