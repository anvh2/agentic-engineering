package config

import (
	"testing"
	"time"
)

func TestACPIdleTimeoutConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value string
		want  time.Duration
	}{
		{name: "default", want: DefaultACPIdle},
		{name: "override", value: "5m", want: 5 * time.Minute},
		{name: "malformed", value: "invalid"},
		{name: "out of range", value: "1ms"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AE_ACP_IDLE_TIMEOUT", tc.value)
			cfg, err := Load()
			if tc.want == 0 {
				if err == nil {
					t.Fatal("invalid ACP timeout accepted")
				}
				return
			}
			if err != nil || cfg.ACPIdle != tc.want {
				t.Fatalf("idle = %s, error = %v, want %s", cfg.ACPIdle, err, tc.want)
			}
		})
	}
}

// D-19: only the default data directory takes earlier builds' browser records.
func TestBrowserImportOnlyForTheDefaultDataDirectory(t *testing.T) {
	t.Setenv("AE_DATA_DIR", "")
	cfg, err := Load()
	if err != nil || !cfg.BrowserImport {
		t.Fatalf("default data directory: import = %v, error = %v", cfg.BrowserImport, err)
	}
	t.Setenv("AE_DATA_DIR", t.TempDir())
	cfg, err = Load()
	if err != nil || cfg.BrowserImport {
		t.Fatalf("explicit data directory: import = %v, error = %v", cfg.BrowserImport, err)
	}
}

func TestDeadlinesAndQuotaAreConfigurable(t *testing.T) {
	t.Setenv("AE_DATA_DIR", t.TempDir())
	t.Setenv("AE_PROBE_TIMEOUT", "9s")
	t.Setenv("AE_MODEL_CATALOG_TIMEOUT", "40s")
	t.Setenv("AE_WORKSPACE_COMMAND_TIMEOUT", "5m")
	t.Setenv("AE_KNOWLEDGE_MAX_BYTES", "8388608")
	cfg, err := Load()
	if err != nil || cfg.ProbeTimeout != 9*time.Second || cfg.ModelCatalogTimeout != 40*time.Second ||
		cfg.WorkspaceCommandTimeout != 5*time.Minute || cfg.KnowledgeMaxBytes != 8<<20 {
		t.Fatalf("config = %+v, %v", cfg, err)
	}
	for env, bad := range map[string]string{"AE_PROBE_TIMEOUT": "10ms", "AE_MODEL_CATALOG_TIMEOUT": "soon", "AE_WORKSPACE_COMMAND_TIMEOUT": "9h", "AE_KNOWLEDGE_MAX_BYTES": "12"} {
		t.Setenv(env, bad)
		if _, err := Load(); err == nil {
			t.Fatalf("%s=%s must be refused", env, bad)
		}
		t.Setenv(env, map[string]string{"AE_PROBE_TIMEOUT": "9s", "AE_MODEL_CATALOG_TIMEOUT": "40s", "AE_WORKSPACE_COMMAND_TIMEOUT": "5m", "AE_KNOWLEDGE_MAX_BYTES": "8388608"}[env])
	}
}

func TestTurnLimitsAreConfigurableWithinBounds(t *testing.T) {
	t.Setenv("AE_DATA_DIR", t.TempDir())
	cfg, err := Load()
	if err != nil || cfg.TurnTimeout != time.Hour || cfg.TurnSilence != 10*time.Minute || cfg.TurnRepeatedFailures != 3 || cfg.TurnToolCalls != 200 {
		t.Fatalf("defaults = %+v, %v", cfg, err)
	}
	for env, values := range map[string]struct{ good, low, high string }{
		"AE_TURN_TIMEOUT":           {"90m", "59s", "5h"},
		"AE_TURN_SILENCE":           {"30m", "0", "5h"},
		"AE_TURN_REPEATED_FAILURES": {"5", "1", "101"},
		"AE_TURN_TOOL_CALLS":        {"500", "0", "10001"},
	} {
		for _, bad := range []string{values.low, values.high, "none"} {
			t.Setenv(env, bad)
			if _, err := Load(); err == nil {
				t.Errorf("%s=%s must be refused: a limit cannot be switched off", env, bad)
			}
		}
		t.Setenv(env, values.good)
	}
	cfg, err = Load()
	if err != nil || cfg.TurnTimeout != 90*time.Minute || cfg.TurnSilence != 30*time.Minute || cfg.TurnRepeatedFailures != 5 || cfg.TurnToolCalls != 500 {
		t.Fatalf("configured = %+v, %v", cfg, err)
	}
}
