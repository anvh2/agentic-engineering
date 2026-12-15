package acpclient

import (
	"context"
	"errors"
	"fmt"
	"strings"

	acp "github.com/coder/acp-go-sdk"
)

const DefaultModel = "Default"

var (
	ErrModelUnsupported          = errors.New("model is not offered by the adapter")
	ErrModelSelectionUnavailable = errors.New("adapter does not support model selection")
	ErrModelNotApplied           = errors.New("adapter did not apply the model")
)

type ModelError struct {
	Harness   string
	Requested string
	Available []string
	Err       error
}

func (e *ModelError) Error() string {
	message := fmt.Sprintf("%s model %q: %v", e.Harness, e.Requested, e.Err)
	if len(e.Available) > 0 {
		message += "; available: " + strings.Join(e.Available, ", ")
	}
	return message
}

func (e *ModelError) Unwrap() error { return e.Err }

func explicitModel(model string) bool {
	model = strings.TrimSpace(model)
	return model != "" && !strings.EqualFold(model, DefaultModel)
}

func modelOption(options []acp.SessionConfigOption) *acp.SessionConfigOptionSelect {
	var named *acp.SessionConfigOptionSelect
	for _, option := range options {
		selector := option.Select
		if selector == nil {
			continue
		}
		if selector.Category != nil && strings.EqualFold(string(*selector.Category), "model") {
			return selector
		}
		if named == nil && strings.EqualFold(string(selector.Id), "model") {
			named = selector
		}
	}
	return named
}

func selectOptions(selector *acp.SessionConfigOptionSelect) []acp.SessionConfigSelectOption {
	var all []acp.SessionConfigSelectOption
	if selector.Options.Ungrouped != nil {
		all = append(all, *selector.Options.Ungrouped...)
	}
	if selector.Options.Grouped != nil {
		for _, group := range *selector.Options.Grouped {
			all = append(all, group.Options...)
		}
	}
	return all
}

func matchModel(options []acp.SessionConfigSelectOption, requested string) (acp.SessionConfigSelectOption, bool) {
	for _, option := range options {
		if strings.EqualFold(string(option.Value), requested) {
			return option, true
		}
	}
	for _, option := range options {
		if strings.EqualFold(option.Name, requested) {
			return option, true
		}
	}
	return acp.SessionConfigSelectOption{}, false
}

func selectSessionModel(ctx context.Context, conn *acp.ClientSideConnection, harness string, sessionID acp.SessionId, requested string, options []acp.SessionConfigOption) error {
	if !explicitModel(requested) {
		return nil
	}
	requested = strings.TrimSpace(requested)
	fail := func(err error, available ...acp.SessionConfigSelectOption) error {
		names := make([]string, 0, len(available))
		for _, option := range available {
			names = append(names, option.Name)
		}
		return &ModelError{Harness: harness, Requested: requested, Available: names, Err: err}
	}
	selector := modelOption(options)
	if selector == nil {
		return fail(ErrModelSelectionUnavailable)
	}
	offered := selectOptions(selector)
	chosen, ok := matchModel(offered, requested)
	if !ok {
		return fail(ErrModelUnsupported, offered...)
	}
	if selector.CurrentValue == chosen.Value {
		return nil
	}
	reply, err := conn.SetSessionConfigOption(ctx, acp.SetSessionConfigOptionRequest{
		ValueId: &acp.SetSessionConfigOptionValueId{ConfigId: selector.Id, SessionId: sessionID, Value: chosen.Value},
	})
	if err != nil {
		return fmt.Errorf("select %s model %q: %w", harness, requested, err)
	}
	applied := modelOption(reply.ConfigOptions)
	if applied == nil || applied.CurrentValue != chosen.Value {
		return fail(ErrModelNotApplied)
	}
	return nil
}
