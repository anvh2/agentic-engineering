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
