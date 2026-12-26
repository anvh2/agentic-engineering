// Package repository is Repository Intelligence: a map of a worktree and
// one-shot code navigation. It keeps no index and no process: every answer is
// read when it is asked for, in the caller's own shell, without the Antra
// application or credentials.
package repository

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Limits of the map and of navigation.
const (
	DefaultMapBytes = 8 << 10
	MinMapBytes     = 1 << 10
	MaxMapBytes     = 32 << 10
	DefaultMapDepth = 2
	MaxMapDepth     = 16
	MaxMapDirs      = 16
	MapTimeout      = 10 * time.Second

	MaxLocations = 100
	MaxNavBytes  = 8 << 10
	NavTimeout   = 60 * time.Second
)

var (
	ErrUsage           = errors.New("invalid arguments")
	ErrNotWorktree     = errors.New("not in a Git worktree")
	ErrTarget          = errors.New("the file cannot be navigated")
	ErrNoProvider      = errors.New("no navigation provider applies")
	ErrProviderMissing = errors.New("the navigation provider is not installed")
	ErrBuildCache      = errors.New("the navigation provider cannot write its build cache")
	ErrProvider        = errors.New("the navigation provider failed")
	ErrTimeout         = errors.New("timed out")
)

// ended names why a run that did not finish stopped.
func ended(ctx context.Context, what string, limit time.Duration) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("%w: %s did not finish within %s", ErrTimeout, what, limit)
	}
	return ctx.Err()
}
