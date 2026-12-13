package cmd

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

func processRecords(dataDir string) (records, evidence string) {
	return filepath.Join(dataDir, "processes"), filepath.Join(dataDir, "process-watcher.log")
}

func startProcessWatcher(dataDir string) (io.Closer, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return agent.StartOrphanWatcher(exec.Command(self, agent.WatchProcessesArg, dataDir))
}

func watchProcesses(dataDir string) error {
	records, evidence := processRecords(dataDir)
	return agent.WatchOrphans(os.Stdin, records, evidence, agent.WatcherPatience)
}
