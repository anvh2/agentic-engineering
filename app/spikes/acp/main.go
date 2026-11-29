package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/coder/acp-go-sdk"
)

// Embed the SDK interface for this initialize-only probe. No session is created;
// any unexpected client callback fails closed at the process boundary.
type probeClient struct{ acp.Client }

func (p *probeClient) RequestPermission(_ context.Context, _ acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	return acp.RequestPermissionResponse{}, fmt.Errorf("permissions unavailable in initialize-only probe")
}

func (p *probeClient) SessionUpdate(_ context.Context, n acp.SessionNotification) error {
	if u := n.Update.AgentMessageChunk; u != nil && u.Content.Text != nil {
		fmt.Print(u.Content.Text.Text)
	}
	return nil
}

func runProbe(ctx context.Context, executable string, prompt bool) (err error) {
	dir, err := os.MkdirTemp("", "ae-acp-probe-*")
	if err != nil {
		return err
	}
	defer func() {
		if cleanupErr := os.RemoveAll(dir); cleanupErr != nil {
			err = errors.Join(err, fmt.Errorf("remove ACP probe directory: %w", cleanupErr))
		}
	}()
	cmd := exec.CommandContext(ctx, executable)
	cmd.Stderr = os.Stderr
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "INITIAL_AGENT_MODE=read-only")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return errors.Join(err, stdin.Close())
	}
	if err := cmd.Start(); err != nil {
		return errors.Join(err, stdin.Close(), stdout.Close())
	}
	defer func() {
		if cleanupErr := stopProbeProcess(cmd, ctx.Err() != nil); cleanupErr != nil {
			err = errors.Join(err, cleanupErr)
		}
	}()
	conn := acp.NewClientSideConnection(&probeClient{}, stdin, stdout)
	response, err := conn.Initialize(ctx, acp.InitializeRequest{ProtocolVersion: acp.ProtocolVersionNumber})
	if err != nil {
		return fmt.Errorf("ACP initialize: %w", err)
	}
	if response.ProtocolVersion != acp.ProtocolVersionNumber {
		return fmt.Errorf("unsupported negotiated protocol: %v", response.ProtocolVersion)
	}
	fmt.Println("ACP initialize succeeded; protocol", response.ProtocolVersion)
	if !prompt {
		return nil
	}
	session, err := conn.NewSession(ctx, acp.NewSessionRequest{Cwd: dir, McpServers: []acp.McpServer{}})
	if err != nil {
		return fmt.Errorf("new session: %w", err)
	}
	result, err := conn.Prompt(ctx, acp.PromptRequest{
		SessionId: session.SessionId,
		Prompt:    []acp.ContentBlock{acp.TextBlock("Reply with ACP_OK only. Do not use tools or modify files.")},
	})
	if err != nil {
		return fmt.Errorf("prompt: %w", err)
	}
	fmt.Printf("\nStop reason: %v\n", result.StopReason)
	return nil
}

func stopProbeProcess(cmd *exec.Cmd, interrupted bool) error {
	killed := false
	var killErr error
	if err := cmd.Process.Kill(); err != nil {
		if !errors.Is(err, os.ErrProcessDone) {
			killErr = fmt.Errorf("kill ACP probe process: %w", err)
		}
	} else {
		killed = true
	}
	if err := cmd.Wait(); err != nil {
		var exitErr *exec.ExitError
		if (!killed && !interrupted) || !errors.As(err, &exitErr) {
			err = fmt.Errorf("wait for ACP probe process: %w", err)
			killErr = errors.Join(killErr, err)
		}
	}
	return killErr
}

func run(args []string) error {
	if (len(args) != 2 && len(args) != 3) || (args[1] != "claude-agent-acp" && args[1] != "codex-acp") {
		return errors.New("usage: acp-spike claude-agent-acp|codex-acp [--prompt]")
	}
	prompt := len(args) == 3 && strings.EqualFold(args[2], "--prompt")
	if len(args) == 3 && !prompt {
		return errors.New("usage: acp-spike claude-agent-acp|codex-acp [--prompt]")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	return runProbe(ctx, args[1], prompt)
}

func main() {
	if err := run(os.Args); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
