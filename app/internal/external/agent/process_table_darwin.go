package agent

import (
	"fmt"
	"time"

	"golang.org/x/sys/unix"
)

// processTable returns every process. It asks the kernel, so ending a harness
// never depends on starting another program.
func processTable() ([]processEntry, error) {
	processes, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	table := make([]processEntry, len(processes))
	for i := range processes {
		process := &processes[i]
		table[i] = processEntry{
			processIdentity: processIdentity{
				pid:     int(process.Proc.P_pid),
				started: time.Unix(process.Proc.P_starttime.Unix()),
			},
			parent: int(process.Eproc.Ppid),
			group:  int(process.Eproc.Pgid),
		}
	}
	return table, nil
}
