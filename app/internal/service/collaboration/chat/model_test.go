package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpadapter"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
)

type scriptedACP struct {
	got acpclient.Prompt
	err error
}

func (s *scriptedACP) Run(_ context.Context, req acpclient.Prompt, _ func(acpclient.Update), _ func(acpclient.Start)) (acpclient.Result, error) {
	s.got = req
	return acpclient.Result{StopReason: "end_turn"}, s.err
}

func (s *scriptedACP) Close() error { return nil }

func TestRunACPPassesTheConfiguredModel(t *testing.T) {
	pool := &scriptedACP{}
	service := New(Config{}, logr.Discard(), pool, knowledge.BuildKnowledgeContext)
	result := service.runACP(context.Background(), acpclient.Prompt{Harness: "Codex", Model: "gpt-5-codex"}, &chatStream{name: "Codex"}, nil)
	if result.Error != "" || pool.got.Model != "gpt-5-codex" {
		t.Fatalf("model %q, error %q", pool.got.Model, result.Error)
	}
}

func TestRunACPReportsModelFailuresActionably(t *testing.T) {
	for _, cause := range []error{acpclient.ErrModelUnsupported, acpclient.ErrModelSelectionUnavailable, acpclient.ErrModelNotApplied} {
		modelErr := &acpclient.ModelError{Harness: "Claude", Requested: "gpt-9", Available: []string{"Sonnet", "Opus"}, Err: cause}
		pool := &scriptedACP{err: fmt.Errorf("start session: %w", modelErr)}
		service := New(Config{}, logr.Discard(), pool, knowledge.BuildKnowledgeContext)
		result := service.runACP(context.Background(), acpclient.Prompt{Harness: "Claude", Model: "gpt-9"}, &chatStream{name: "Claude"}, nil)
		for _, want := range []string{"gpt-9", cause.Error(), "Sonnet, Opus", "Default"} {
			if !strings.Contains(result.Error, want) {
				t.Errorf("%v: error %q lacks %q", cause, result.Error, want)
			}
		}
		if strings.Contains(result.Error, "installation") || strings.Contains(result.Error, "login") {
			t.Errorf("a model failure was reported as an installation or login problem: %q", result.Error)
		}
	}
}

func TestRunACPKeepsAdapterFailuresGeneric(t *testing.T) {
	service := New(Config{}, logr.Discard(), &scriptedACP{err: errors.New("token sk-secret rejected")}, knowledge.BuildKnowledgeContext)
	result := service.runACP(context.Background(), acpclient.Prompt{Harness: "Claude", Model: "opus"}, &chatStream{name: "Claude"}, nil)
	if !strings.Contains(result.Error, "ACP request failed") || strings.Contains(result.Error, "sk-secret") {
		t.Fatalf("error %q", result.Error)
	}
}

func TestRunACPClassifiesAdapterInstallationFailures(t *testing.T) {
	for kind, want := range map[acpadapter.Kind]string{
		acpadapter.KindNotInstalled: "Team › Harnesses",
		acpadapter.KindOffline:      "Check the connection",
		acpadapter.KindIncompatible: "Update the CLI",
		acpadapter.KindProtocol:     "ACP handshake",
	} {
		cause := acpadapter.NewError("Claude", kind, errors.New("token sk-secret rejected"))
		service := New(Config{}, logr.Discard(), &scriptedACP{err: fmt.Errorf("start: %w", cause)}, knowledge.BuildKnowledgeContext)
		// Only process failures carry text from the adapter; the others are
		// written by the installer and name versions and hosts, not secrets.
		foreign := kind == acpadapter.KindProtocol || kind == acpadapter.KindStart
		result := service.runACP(context.Background(), acpclient.Prompt{Harness: "Claude"}, &chatStream{name: "Claude"}, nil)
		if !strings.Contains(result.Error, want) || (foreign && strings.Contains(result.Error, "sk-secret")) || strings.Contains(result.Error, "verify the native login") {
			t.Errorf("%s: error %q", kind, result.Error)
		}
	}
}

func TestNormalizedModel(t *testing.T) {
	for model, want := range map[string]string{"": "", " default ": "", "Default": "", "opus": "opus", " opus ": "opus"} {
		if got := normalizedModel(model); got != want {
			t.Errorf("normalizedModel(%q) = %q, want %q", model, got, want)
		}
	}
}
