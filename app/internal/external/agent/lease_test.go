package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A native process that outlives the application must keep the workspace lease,
// so a restarted application cannot launch a second writer.
func TestLeaseIsHeldByASurvivingNativeProcess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "workspace.lock")
	lease, err := OpenLease(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		process := ProcessSpec{
			Path:       "/bin/sh",
			Args:       []string{"-c", "echo ready; exec sleep 30"},
			LeaseFiles: []*os.File{lease},
			OnLine:     func([]byte) { close(started) },
			Grace:      time.Second,
		}
		_, err := RunProcess(ctx, process)
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("child did not start")
	}
	// The application's own descriptor goes away, as it would in a crash.
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	if second, err := OpenLease(path); err == nil {
		_ = second.Close()
		t.Fatal("lease was released while the native process was running")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	second, err := OpenLease(path)
	if err != nil {
		t.Fatalf("lease not released after the native process exited: %v", err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
}
