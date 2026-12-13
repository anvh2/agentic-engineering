package runtime

type RunBinding struct {
	ExecutionUID      string   `json:"executionUid"`
	Attempt           int      `json:"attempt"`
	Purpose           string   `json:"purpose"`
	Workdir           string   `json:"workdir"`
	AdditionalDirs    []string `json:"additionalDirs"`
	BinaryPath        string   `json:"binaryPath"`
	BinaryVersion     string   `json:"binaryVersion"`
	KnowledgeRevision string   `json:"knowledgeRevision"`
	Model             string   `json:"model"`
	Effort            string   `json:"effort,omitempty"`
	AssignedGroups    []string `json:"assignedGroups"`
	LaunchFingerprint string   `json:"launchProfile,omitempty"`
}
