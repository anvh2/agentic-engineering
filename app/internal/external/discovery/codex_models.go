package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

const (
	catalogRequest = 2
	configRequest  = 3
)

type codexModel struct {
	ID          string `json:"id"`
	Model       string `json:"model"`
	DisplayName string `json:"displayName"`
	Description string `json:"description"`
	Hidden      bool   `json:"hidden"`
}

type codexAccount struct {
	catalog  []codexModel
	model    string
	provider string
}

type ModelUnavailableError struct {
	Requested  string
	FromConfig bool
	Available  []string
}

func (e *ModelUnavailableError) Error() string {
	source := "agent model"
	if e.FromConfig {
		source = "model in the Codex configuration"
	}
	return fmt.Sprintf("%s %q is not in the signed-in account's catalog; available: %s",
		source, e.Requested, strings.Join(e.Available, ", "))
}

func ResolveCodexModel(parent context.Context, binaryPath, requested string) (string, error) {
	if !filepath.IsAbs(binaryPath) {
		return "", errors.New("Codex executable path must be absolute")
	}
	account, err := readCodexAccount(parent, binaryPath)
	useDefault := requested == "" || requested == "Default"
	if err != nil && useDefault && parent.Err() == nil {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	wanted := requested
	if useDefault {
		if account.model == "" || account.provider != "" && account.provider != "openai" {
			return "", nil
		}
		wanted = account.model
	}
	available := make([]string, 0, len(account.catalog))
	for _, model := range account.catalog {
		if wanted == model.ID || wanted == model.Model {
			if useDefault {
				return "", nil
			}
			return model.Model, nil
		}
		if !model.Hidden {
			available = append(available, model.Model)
		}
	}
	slices.Sort(available)
	return "", &ModelUnavailableError{
		Requested:  wanted,
		FromConfig: useDefault,
		Available:  available,
	}
}

func readCodexAccount(parent context.Context, binaryPath string) (codexAccount, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return codexAccount{}, fmt.Errorf("resolve home directory for model discovery: %w", err)
	}
	ctx, cancel := context.WithTimeout(parent, Timeouts().ModelCatalog)
	defer cancel()
	requests := strings.Join([]string{
		`{"id":1,"method":"initialize","params":{"clientInfo":{"name":"agentic-engineering","version":"2"},"capabilities":{"experimentalApi":true}}}`,
		`{"id":2,"method":"model/list","params":{"includeHidden":true,"limit":100}}`,
		`{"id":3,"method":"config/read","params":{"includeLayers":false}}`,
		"",
	}, "\n")
	var (
		account     codexAccount
		protocolErr error
		answered    = map[int]bool{}
		replied     = make(chan struct{})
		once        sync.Once
	)
	process := agent.ProcessSpec{
		Path:      binaryPath,
		Args:      []string{"app-server", "--listen", "stdio://"},
		Env:       agent.CleanEnv(nil),
		Dir:       home,
		Stdin:     []byte(requests),
		HoldStdin: replied,
		OnLine: func(line []byte) {
			var response struct {
				ID     int `json:"id"`
				Result struct {
					Data   []codexModel `json:"data"`
					Config struct {
						Model    *string `json:"model"`
						Provider *string `json:"model_provider"`
					} `json:"config"`
				} `json:"result"`
				Error json.RawMessage `json:"error"`
			}
			if err := json.Unmarshal(line, &response); err != nil || response.ID != catalogRequest && response.ID != configRequest {
				return
			}
			failed := len(response.Error) > 0 && string(response.Error) != "null"
			if response.ID == catalogRequest {
				if failed {
					protocolErr = errors.New("Codex model catalog request failed")
				}
				account.catalog = append([]codexModel(nil), response.Result.Data...)
			} else if !failed {
				if response.Result.Config.Model != nil {
					account.model = *response.Result.Config.Model
				}
				if response.Result.Config.Provider != nil {
					account.provider = *response.Result.Config.Provider
				}
			}
			answered[response.ID] = true
			if answered[catalogRequest] && answered[configRequest] {
				once.Do(func() { close(replied) })
			}
		},
	}
	result, runErr := agent.RunProcess(ctx, process)
	if err := errors.Join(runErr, protocolErr); err != nil {
		return codexAccount{}, fmt.Errorf("inspect Codex model catalog: %w", err)
	}
	if err := parent.Err(); err != nil {
		return codexAccount{}, err
	}
	if len(account.catalog) == 0 {
		return codexAccount{}, fmt.Errorf("Codex model catalog is unavailable (exit code %d)", result.ExitCode)
	}
	return account, nil
}
