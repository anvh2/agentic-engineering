package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

const modelCatalogTimeout = 15 * time.Second

type codexModel struct {
	ID        string `json:"id"`
	Model     string `json:"model"`
	IsDefault bool   `json:"isDefault"`
}

// ResolveCodexModel validates a configured override against the authenticated
// native catalog without starting an inference turn. An unavailable override
// uses the catalog's declared default, matching Codex's explicit provider
// fallback semantics rather than guessing a replacement model.
func ResolveCodexModel(parent context.Context, binaryPath, requested string) (string, error) {
	if requested == "" || requested == "Default" {
		return "", nil
	}
	if !filepath.IsAbs(binaryPath) {
		return "", errors.New("Codex executable path must be absolute")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory for model discovery: %w", err)
	}
	ctx, cancel := context.WithTimeout(parent, modelCatalogTimeout)
	defer cancel()
	requests := strings.Join([]string{
		`{"id":1,"method":"initialize","params":{"clientInfo":{"name":"agentic-engineering","version":"2"},"capabilities":{"experimentalApi":true}}}`,
		`{"id":2,"method":"model/list","params":{"includeHidden":false,"limit":100}}`,
		"",
	}, "\n")
	var (
		catalog     []codexModel
		protocolErr error
	)
	result, runErr := agent.RunProcess(ctx, agent.ProcessSpec{
		Path:  binaryPath,
		Args:  []string{"app-server", "--listen", "stdio://"},
		Env:   agent.CleanEnv(nil),
		Dir:   home,
		Stdin: []byte(requests),
		OnLine: func(line []byte) {
			var response struct {
				ID     int `json:"id"`
				Result struct {
					Data []codexModel `json:"data"`
				} `json:"result"`
				Error json.RawMessage `json:"error"`
			}
			if err := json.Unmarshal(line, &response); err != nil || response.ID != 2 {
				return
			}
			if len(response.Error) > 0 && string(response.Error) != "null" {
				protocolErr = errors.New("Codex model catalog request failed")
				return
			}
			catalog = append([]codexModel(nil), response.Result.Data...)
		},
	})
	if err := errors.Join(runErr, protocolErr); err != nil {
		return "", fmt.Errorf("inspect Codex model catalog: %w", err)
	}
	if result.ExitCode != 0 || len(catalog) == 0 {
		return "", errors.New("Codex model catalog is unavailable")
	}
	for _, model := range catalog {
		if requested == model.ID || requested == model.Model {
			return model.Model, nil
		}
	}
	for _, model := range catalog {
		if model.IsDefault {
			return model.Model, nil
		}
	}
	return "", fmt.Errorf("Codex model %q is unavailable and the catalog has no default", requested)
}
