package runtime

// RunBinding links a native turn to a durable Working attempt and records the
// effective launch configuration. Legacy standalone objectives omit it.
type RunBinding struct {
	ExecutionUID      string   `json:"executionUid"`
	Attempt           int      `json:"attempt"`
	Purpose           string   `json:"purpose"`
	Workdir           string   `json:"workdir"`
	AdditionalDirs    []string `json:"additionalDirs"`
	BinaryPath        string   `json:"binaryPath"`
	BinaryVersion     string   `json:"binaryVersion"`
	KnowledgeRevision string   `json:"knowledgeRevision"`
	// Model is the resolved override passed to this run; empty means the
	// harness default.
	Model          string   `json:"model"`
	Effort         string   `json:"effort,omitempty"`
	AssignedGroups []string `json:"assignedGroups"`
	// LaunchFingerprint identifies the run's effective launch configuration
	// (agent.LaunchConfig.Fingerprint): profile and explicit overrides. A
	// session is resumed only under the fingerprint it last ran with. Without
	// overrides it is the profile name, so the key stays "launchProfile" and
	// records written before overrides existed read the same. Empty in records
	// written before profiles were recorded, all of which launched NATIVE.
	LaunchFingerprint string `json:"launchProfile,omitempty"`
}
