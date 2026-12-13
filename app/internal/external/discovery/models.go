package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	configurationapi "github.com/anvh2/agentic-engineering/app/internal/service/configuration/api"
)

type ModelOption = configurationapi.ModelOption

const claudeInitializeRequest = "models"

// ListModels returns the models the harness's own CLI offers the signed-in
// account, the same list its /model command shows. It starts no inference turn.
// Default comes first and lets the CLI choose.
func ListModels(ctx context.Context, harness, override string) ([]ModelOption, error) {
	if options, ok := mockModels(harness); ok {
		return options, nil
	}
	status := Scan(ctx, harness, override)
	if status.State != "CONNECTED" {
		return nil, fmt.Errorf("%s is not connected: %s", agent.Kind(harness).Label(), status.Diagnostic)
	}
	path, err := filepath.EvalSymlinks(status.Path)
	if err != nil {
		return nil, fmt.Errorf("resolve %s executable: %w", agent.Kind(harness).Label(), err)
	}
	options := []ModelOption{{
		Value:       configurationapi.DefaultModel,
		Label:       "Default",
		Description: "Let " + agent.Kind(harness).Label() + " choose its default model",
	}}
	var listed []ModelOption
	switch harness {
	case "CLAUDE":
		listed, err = claudeModels(ctx, path)
	case "CODEX":
		listed, err = codexModels(ctx, path)
	default:
		err = errors.New("unsupported agent")
	}
	if err != nil {
		return nil, err
	}
	return append(options, listed...), nil
}

// claudeModels asks Claude Code to initialize a stream session and reads the
// model list from its reply. Sending no prompt means no inference.
func claudeModels(parent context.Context, binaryPath string) ([]ModelOption, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve home directory for model discovery: %w", err)
	}
	ctx, cancel := context.WithTimeout(parent, Timeouts().ModelCatalog)
	defer cancel()
	request := fmt.Sprintf(`{"type":"control_request","request_id":%q,"request":{"subtype":"initialize"}}`+"\n", claudeInitializeRequest)
	var (
		listed   []ModelOption
		replyErr error
		replied  = make(chan struct{})
		once     sync.Once
	)
	process := agent.ProcessSpec{
		Path:      binaryPath,
		Args:      []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose"},
		Env:       agent.CleanEnv(nil),
		Dir:       home,
		Stdin:     []byte(request),
		HoldStdin: replied,
		OnLine: func(line []byte) {
			var event struct {
				Type     string `json:"type"`
				Response struct {
					Subtype   string `json:"subtype"`
					RequestID string `json:"request_id"`
					Error     string `json:"error"`
					Response  struct {
						Models []struct {
							Value       string `json:"value"`
							DisplayName string `json:"displayName"`
							Description string `json:"description"`
						} `json:"models"`
					} `json:"response"`
				} `json:"response"`
			}
			if json.Unmarshal(line, &event) != nil || event.Type != "control_response" || event.Response.RequestID != claudeInitializeRequest {
				return
			}
			if event.Response.Subtype != "success" {
				replyErr = errors.New("Claude model list request failed")
			}
			for _, m := range event.Response.Response.Models {
				// "default" is the CLI's own choice, already offered as Default.
				if m.Value == "" || strings.EqualFold(m.Value, "default") {
					continue
				}
				// The CLI lists aliases such as sonnet; the version behind one is
				// only known once a run starts, so no version is guessed here.
				label := m.DisplayName
				if label == "" || label == m.Value {
					label = capitalize(m.Value)
				}
				listed = append(listed, ModelOption{Value: m.Value, Label: label, Description: m.Description})
			}
			once.Do(func() { close(replied) })
		},
	}
	result, runErr := agent.RunProcess(ctx, process)
	if err := errors.Join(runErr, replyErr); err != nil {
		return nil, fmt.Errorf("list Claude models: %w", err)
	}
	if err := parent.Err(); err != nil {
		return nil, err
	}
	if listed == nil && result.ExitCode != 0 {
		return nil, fmt.Errorf("Claude model list is unavailable (exit code %d)", result.ExitCode)
	}
	return listed, nil
}

// codexModels lists the visible models of the account's Codex catalog.
func codexModels(ctx context.Context, binaryPath string) ([]ModelOption, error) {
	account, err := readCodexAccount(ctx, binaryPath)
	if err != nil {
		return nil, err
	}
	var listed []ModelOption
	for _, m := range account.catalog {
		if m.Hidden || m.Model == "" {
			continue
		}
		label := m.DisplayName
		if label == "" {
			label = m.Model
		}
		listed = append(listed, ModelOption{Value: m.Model, Label: label, Description: m.Description})
	}
	return listed, nil
}

// capitalize writes an alias such as "sonnet" the way the CLI's own display
// names are written, without changing what it says.
func capitalize(value string) string {
	if value == "" {
		return value
	}
	return strings.ToUpper(value[:1]) + value[1:]
}
