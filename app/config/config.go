// Package config reads configuration for the V2 desktop process.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const DefaultACPIdle = 10 * time.Minute

// maxSQLiteConns bounds the configured pool of the collaboration database.
const maxSQLiteConns = 64

type Config struct {
	DataDir            string
	CacheDir           string
	ACPIdle            time.Duration
	ChatTimeout        time.Duration
	GitTimeout         time.Duration
	GitRefsTimeout     time.Duration
	ShutdownTimeout    time.Duration
	NativeTurnLimit    int
	EventBatchSize     int
	EventCapacity      int
	EventFlushInterval time.Duration
	// ProbeTimeout bounds a harness version or login probe.
	ProbeTimeout time.Duration
	// ModelCatalogTimeout bounds the Codex model catalog request.
	ModelCatalogTimeout time.Duration
	// WorkspaceCommandTimeout bounds one Git command run for a workspace.
	WorkspaceCommandTimeout time.Duration
	// TurnTimeout, TurnSilence, TurnRepeatedFailures and TurnToolCalls bound
	// one native turn of an issue execution.
	TurnTimeout          time.Duration
	TurnSilence          time.Duration
	TurnRepeatedFailures int
	TurnToolCalls        int
	// KnowledgeMaxBytes bounds a synced knowledge checkout, .git included.
	KnowledgeMaxBytes int64
	// SQLiteMaxOpenConns, SQLiteMaxIdleConns and SQLiteConnLifetime size the
	// pool of the collaboration database. It is one local WAL file: eight
	// connections serve concurrent reads beside its single writer, two stay
	// warm between turns, and a connection never expires (0) because there is
	// no server behind it to rebalance.
	SQLiteMaxOpenConns int
	SQLiteMaxIdleConns int
	SQLiteConnLifetime time.Duration
}

func Load() (Config, error) {
	cfg := Config{
		ACPIdle:                 DefaultACPIdle,
		ChatTimeout:             20 * time.Minute,
		GitTimeout:              120 * time.Second,
		GitRefsTimeout:          30 * time.Second,
		ShutdownTimeout:         30 * time.Second,
		EventBatchSize:          100,
		EventCapacity:           4096,
		EventFlushInterval:      250 * time.Millisecond,
		ProbeTimeout:            5 * time.Second,
		ModelCatalogTimeout:     15 * time.Second,
		WorkspaceCommandTimeout: 2 * time.Minute,
		TurnTimeout:             60 * time.Minute,
		TurnSilence:             10 * time.Minute,
		TurnRepeatedFailures:    3,
		TurnToolCalls:           200,
		KnowledgeMaxBytes:       64 << 20,
		SQLiteMaxOpenConns:      8,
		SQLiteMaxIdleConns:      2,
	}
	if value := os.Getenv("AE_ACP_IDLE_TIMEOUT"); value != "" {
		timeout, err := time.ParseDuration(value)
		if err != nil || timeout < time.Second || timeout > 24*time.Hour {
			return Config{}, fmt.Errorf("AE_ACP_IDLE_TIMEOUT must be a duration between 1s and 24h")
		}
		cfg.ACPIdle = timeout
	}
	for _, setting := range []struct {
		env      string
		target   *int
		min, max int
	}{
		{"AE_EVENT_BATCH_SIZE", &cfg.EventBatchSize, 1, 4096},
		{"AE_EVENT_CAPACITY", &cfg.EventCapacity, 1, 65536},
		{"AE_TURN_REPEATED_FAILURES", &cfg.TurnRepeatedFailures, 2, 100},
		{"AE_TURN_TOOL_CALLS", &cfg.TurnToolCalls, 1, 10000},
		{"AE_SQLITE_MAX_OPEN_CONNS", &cfg.SQLiteMaxOpenConns, 1, maxSQLiteConns},
		{"AE_SQLITE_MAX_IDLE_CONNS", &cfg.SQLiteMaxIdleConns, 0, maxSQLiteConns},
	} {
		if value := os.Getenv(setting.env); value != "" {
			n, err := strconv.Atoi(value)
			if err != nil || n < setting.min || n > setting.max {
				return Config{}, fmt.Errorf("%s must be between %d and %d", setting.env, setting.min, setting.max)
			}
			*setting.target = n
		}
	}
	if cfg.EventCapacity < cfg.EventBatchSize {
		return Config{}, fmt.Errorf("AE_EVENT_CAPACITY must be at least AE_EVENT_BATCH_SIZE")
	}
	if cfg.SQLiteMaxIdleConns > cfg.SQLiteMaxOpenConns {
		return Config{}, fmt.Errorf("AE_SQLITE_MAX_IDLE_CONNS must not exceed AE_SQLITE_MAX_OPEN_CONNS")
	}
	if value := os.Getenv("AE_SQLITE_CONN_LIFETIME"); value != "" {
		lifetime, err := time.ParseDuration(value)
		if err != nil || lifetime < 0 || lifetime > 24*time.Hour {
			return Config{}, fmt.Errorf("AE_SQLITE_CONN_LIFETIME must be a duration between 0 and 24h")
		}
		cfg.SQLiteConnLifetime = lifetime
	}
	if value := os.Getenv("AE_EVENT_FLUSH_INTERVAL"); value != "" {
		interval, err := time.ParseDuration(value)
		if err != nil || interval < time.Millisecond || interval > 5*time.Second {
			return Config{}, fmt.Errorf("AE_EVENT_FLUSH_INTERVAL must be between 1ms and 5s")
		}
		cfg.EventFlushInterval = interval
	}
	for _, setting := range []struct {
		env      string
		target   *time.Duration
		min, max time.Duration
	}{
		{"AE_PROBE_TIMEOUT", &cfg.ProbeTimeout, time.Second, time.Minute},
		{"AE_MODEL_CATALOG_TIMEOUT", &cfg.ModelCatalogTimeout, time.Second, 5 * time.Minute},
		{"AE_WORKSPACE_COMMAND_TIMEOUT", &cfg.WorkspaceCommandTimeout, 5 * time.Second, time.Hour},
		{"AE_TURN_TIMEOUT", &cfg.TurnTimeout, time.Minute, 4 * time.Hour},
		{"AE_TURN_SILENCE", &cfg.TurnSilence, time.Minute, 4 * time.Hour},
	} {
		if value := os.Getenv(setting.env); value != "" {
			d, err := time.ParseDuration(value)
			if err != nil || d < setting.min || d > setting.max {
				return Config{}, fmt.Errorf("%s must be a duration between %s and %s", setting.env, setting.min, setting.max)
			}
			*setting.target = d
		}
	}
	if value := os.Getenv("AE_KNOWLEDGE_MAX_BYTES"); value != "" {
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil || n < 1<<20 || n > 1<<30 {
			return Config{}, fmt.Errorf("AE_KNOWLEDGE_MAX_BYTES must be between 1048576 and 1073741824")
		}
		cfg.KnowledgeMaxBytes = n
	}
	cfg.DataDir = os.Getenv("AE_DATA_DIR")
	// Earlier builds kept records in the desktop's browser storage, which
	// belongs to the default data directory. An explicit directory starts
	// empty and never imports them.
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
