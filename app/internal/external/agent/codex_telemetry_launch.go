package agent

// CodexTelemetryTarget is supplied only by the managed runtime. Home must
// identify the same Codex home used by the child process.
type CodexTelemetryTarget struct {
	Home   string
	Config CodexTelemetry
	Token  string `json:"-"`
}

func prepareCodexTelemetryArgs(args []string, target CodexTelemetryTarget) ([]string, func() error, error) {
	profile, cleanup, err := StageCodexTelemetryProfile(target.Home, target.Config, target.Token)
	if err != nil {
		return nil, nil, err
	}
	// Global options precede exec, including exec resume.
	result := append([]string{"--profile", profile}, args...)
	return result, cleanup, nil
}
