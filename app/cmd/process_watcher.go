package cmd

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

// processRecords returns where the process trees of native turns are recorded
// and where the process watcher reports what it did.
func processRecords(dataDir string) (records, evidence string) {
	return filepath.Join(dataDir, "processes"), filepath.Join(dataDir, "process-watcher.log")
}

// startProcessWatcher starts this binary as the watcher that ends the native
// processes of this application as soon as it is gone, a crash included
// (ADR-009). Without it they are ended at the next start.
func startProcessWatcher(dataDir string) (io.Closer, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return agent.StartOrphanWatcher(exec.Command(self, agent.WatchProcessesArg, dataDir))
}

// watchProcesses is the whole run of the binary in watcher mode.
func watchProcesses(dataDir string) error {
	records, evidence := processRecords(dataDir)
	return agent.WatchOrphans(os.Stdin, records, evidence, agent.WatcherPatience)
}
