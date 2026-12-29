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

func TestTurnAndChatLimitsAreConfigurableWithinBounds(t *testing.T) {
	t.Setenv("AE_DATA_DIR", t.TempDir())
	cfg, err := Load()
	if err != nil || cfg.TurnTimeout != time.Hour || cfg.TurnSilence != 10*time.Minute || cfg.TurnRepeatedFailures != 3 || cfg.TurnToolCalls != 200 || cfg.ContextTurnBytes != 64<<10 ||
		cfg.ChatTimeout != 12*time.Hour || cfg.ChatSilence != 30*time.Minute || cfg.ChatConcurrency != 3 {
		t.Fatalf("defaults = %+v, %v", cfg, err)
	}
	for env, values := range map[string]struct{ good, low, high string }{
		"AE_CHAT_TIMEOUT":           {"2h", "30s", "25h"},
		"AE_CHAT_SILENCE":           {"20m", "0", "5h"},
		"AE_CHAT_CONCURRENCY":       {"5", "0", "9"},
		"AE_TURN_TIMEOUT":           {"90m", "59s", "5h"},
		"AE_TURN_SILENCE":           {"30m", "0", "5h"},
		"AE_TURN_REPEATED_FAILURES": {"5", "1", "101"},
		"AE_TURN_TOOL_CALLS":        {"500", "0", "10001"},
		"AE_CONTEXT_TURN_BYTES":     {"32768", "16383", "1048577"},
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
	if err != nil || cfg.TurnTimeout != 90*time.Minute || cfg.TurnSilence != 30*time.Minute || cfg.TurnRepeatedFailures != 5 || cfg.TurnToolCalls != 500 ||
		cfg.ChatTimeout != 2*time.Hour || cfg.ChatSilence != 20*time.Minute || cfg.ChatConcurrency != 5 {
		t.Fatalf("configured = %+v, %v", cfg, err)
	}
}

func TestSQLitePoolIsConfigurableWithinBounds(t *testing.T) {
	t.Setenv("AE_DATA_DIR", t.TempDir())
	cfg, err := Load()
	if err != nil || cfg.SQLiteMaxOpenConns != 8 || cfg.SQLiteMaxIdleConns != 2 || cfg.SQLiteConnLifetime != 0 {
		t.Fatalf("defaults = %+v, %v", cfg, err)
	}
	t.Setenv("AE_SQLITE_MAX_OPEN_CONNS", "4")
	t.Setenv("AE_SQLITE_MAX_IDLE_CONNS", "0")
	t.Setenv("AE_SQLITE_CONN_LIFETIME", "1h")
	cfg, err = Load()
	if err != nil || cfg.SQLiteMaxOpenConns != 4 || cfg.SQLiteMaxIdleConns != 0 || cfg.SQLiteConnLifetime != time.Hour {
		t.Fatalf("configured = %+v, %v", cfg, err)
	}
	for env, values := range map[string]struct{ bad, good string }{
		"AE_SQLITE_MAX_OPEN_CONNS": {"65", "4"},
		"AE_SQLITE_MAX_IDLE_CONNS": {"5", "0"},
		"AE_SQLITE_CONN_LIFETIME":  {"-1s", "1h"},
	} {
		t.Setenv(env, values.bad)
		if _, err := Load(); err == nil {
			t.Errorf("%s=%s must be refused", env, values.bad)
		}
		t.Setenv(env, values.good)
	}
}
