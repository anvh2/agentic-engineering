package acpclient

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/coder/acp-go-sdk"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpadapter"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

// probeDeadline bounds one handshake.
const probeDeadline = 20 * time.Second

// Probe starts the adapter and completes the ACP initialize handshake, then
// stops it. It starts no session and sends no prompt, so it spends no quota.
func Probe(ctx context.Context, harness, cliPath string, launch acpadapter.Launch) (err error) {
	ctx, cancel := context.WithTimeout(ctx, probeDeadline)
	defer cancel()
	if err := agent.NativeLaunchAllowed(); err != nil {
		return err
	}
	cmd := exec.Command(launch.Executable, launch.Args...)
	env := map[string]string{"PATH": filepath.Dir(cliPath) + string(os.PathListSeparator) + agent.ResolvedPATH(), "INITIAL_AGENT_MODE": "read-only"}
	for key, value := range launch.Env {
		env[key] = value
	}
	cmd.Env = agent.CleanEnv(env)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return acpadapter.NewError(harness, acpadapter.KindStart, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return errors.Join(acpadapter.NewError(harness, acpadapter.KindStart, err), closeACPStream(stdin, "stdin"))
	}
	if err := cmd.Start(); err != nil {
		return errors.Join(acpadapter.NewError(harness, acpadapter.KindStart, err), closeACPStream(stdin, "stdin"), closeACPStream(stdout, "stdout"))
	}
	conn := acp.NewClientSideConnection(&desktopACPClient{}, stdin, stdout)
	defer func() {
		killErr := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(killErr, syscall.ESRCH) {
			killErr = nil
		}
		_ = cmd.Wait() // the process was killed; its exit status is expected to be a signal
		<-conn.Done()
		err = errors.Join(err, killErr, closeACPStream(stdin, "stdin"), closeACPStream(stdout, "stdout"))
	}()
	init, err := conn.Initialize(ctx, acp.InitializeRequest{ProtocolVersion: acp.ProtocolVersionNumber})
	if err != nil {
		return acpadapter.NewError(harness, acpadapter.KindProtocol, fmt.Errorf("ACP initialize: %w", err))
	}
	if init.ProtocolVersion != acp.ProtocolVersionNumber {
		return acpadapter.NewError(harness, acpadapter.KindProtocol, errors.New("unsupported ACP protocol"))
	}
	return nil
}
