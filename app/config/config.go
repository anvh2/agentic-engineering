// Package config reads configuration for the V2 desktop process.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const DefaultACPIdle = 10 * time.Minute

type Config struct {
	DataDir         string
	CacheDir        string
	ACPIdle         time.Duration
	ChatTimeout     time.Duration
	GitTimeout      time.Duration
	GitRefsTimeout  time.Duration
	ShutdownTimeout time.Duration
	LegacyChat      bool
}

func Load() (Config, error) {
	cfg := Config{
		ACPIdle:         DefaultACPIdle,
		ChatTimeout:     20 * time.Minute,
		GitTimeout:      120 * time.Second,
		GitRefsTimeout:  30 * time.Second,
		ShutdownTimeout: 30 * time.Second,
		LegacyChat:      os.Getenv("AE_CHAT_RUNTIME") == "legacy",
	}
	if value := os.Getenv("AE_ACP_IDLE_TIMEOUT"); value != "" {
		timeout, err := time.ParseDuration(value)
		if err != nil || timeout < time.Second || timeout > 24*time.Hour {
			return Config{}, fmt.Errorf("AE_ACP_IDLE_TIMEOUT must be a duration between 1s and 24h")
		}
		cfg.ACPIdle = timeout
	}
	cfg.DataDir = os.Getenv("AE_DATA_DIR")
	if cfg.DataDir == "" {
		directory, err := os.UserConfigDir()
		if err != nil {
			return Config{}, fmt.Errorf("resolve desktop configuration directory: %w", err)
		}
		cfg.DataDir = filepath.Join(directory, "agentic-engineering", "v2")
	}
	if !filepath.IsAbs(cfg.DataDir) {
		return Config{}, fmt.Errorf("AE_DATA_DIR must be an absolute path")
	}
	directory, err := os.UserCacheDir()
	if err != nil {
		return Config{}, fmt.Errorf("resolve desktop cache directory: %w", err)
	}
	cfg.CacheDir = filepath.Join(directory, "agentic-engineering")
	return cfg, nil
}
