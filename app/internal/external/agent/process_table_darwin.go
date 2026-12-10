package agent

import (
	"fmt"
	"time"

	"golang.org/x/sys/unix"
)

// processTable returns every process by its parent's ID. It asks the kernel,
// so ending a harness never depends on starting another program.
func processTable() (map[int][]processIdentity, error) {
	processes, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	table := map[int][]processIdentity{}
	for i := range processes {
		process := &processes[i]
		parent := int(process.Eproc.Ppid)
		table[parent] = append(table[parent], processIdentity{
			pid:     int(process.Proc.P_pid),
			started: time.Unix(process.Proc.P_starttime.Unix()),
		})
	}
	return table, nil
}
