//go:build integration

package collaboration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/handler/mcp"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/memory"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/coretest"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/turntest"
	"github.com/go-logr/logr"
)

func TestRealSocketAuthenticationSingleFlightAndRevocation(t *testing.T) {
	ctx := context.Background()
	fixture := coretest.New(t)
	service := fixture.Service
	endpoint, err := mcp.Start(ctx, service.Runtime, service.Mailbox, memory.NewChats(nil), logr.Discard())
	if err != nil {
		t.Fatalf("start loopback MCP: %v", err)
	}
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := endpoint.Close(closeCtx); err != nil {
			t.Errorf("close MCP: %v", err)
		}
	})
	probe := &turntest.Adapter{
		KindValue: agent.Codex,
		Started:   make(chan agent.TurnSpec, 1),
		Release:   make(chan struct{}),
	}
	r, participant := turntest.New(t, fixture, endpoint.URL, probe)
	binary := agent.Binary{Kind: agent.Codex, Path: "/bin/true", Version: "fixture"}
	type outcome struct {
		report exemodels.TurnReport
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		report, err := r.RunTurn(ctx, turntest.Request(participant, "test socket", binary))
		done <- outcome{report, err}
	}()
	var spec agent.TurnSpec
	select {
	case spec = <-probe.Started:
	case <-time.After(3 * time.Second):
		t.Fatal("turn did not start")
	}
	if _, err := r.RunTurn(ctx, turntest.Request(participant, "concurrent", binary)); err == nil {
		t.Fatal("participant accepted a concurrent turn")
	}
	call := func(token string, method string) int {
		t.Helper()
		body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method,
			"params": map[string]any{"protocolVersion": "2025-06-18",
				"capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "fixture", "version": "1"}}})
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.URL, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if err := resp.Body.Close(); err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode
	}
	if code := call("wrong-token", "initialize"); code != 401 {
		t.Fatalf("unauthorized socket: %d", code)
	}
	if code := call(spec.Token, "initialize"); code != 200 {
		t.Fatalf("authorized socket: %d", code)
	}
	close(probe.Release)
	select {
	case finished := <-done:
		if finished.err != nil || finished.report.Status != models.TurnStatusSucceeded {
			t.Fatalf("turn failed: %+v %v", finished.report, finished.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("turn did not finish")
	}
	if code := call(spec.Token, "initialize"); code != 401 {
		t.Fatalf("revoked token accepted: %d", code)
	}
}
