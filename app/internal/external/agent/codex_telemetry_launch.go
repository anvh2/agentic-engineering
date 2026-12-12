package agent

// CodexTelemetryTarget is supplied only by the managed runtime. Home must
// identify the same Codex home used by the child process.
type CodexTelemetryTarget struct {
	Home   string
	Config CodexTelemetry
	Token  string `json:"-"`
}
