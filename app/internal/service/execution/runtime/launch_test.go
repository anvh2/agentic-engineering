package runtime

import (
	"context"
	"errors"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestLauncherKeepsTheOwnersLastKnownChoicesWhenTheStoreCannotBeRead(t *testing.T) {
	desktop := models.DesktopSettings{ClaudeIsolation: models.ClaudeIsolationNativeDefaults, RequireSkillExclusions: true}
	var failing bool
	launcher := NewLauncher(func(context.Context) (models.Settings, error) {
		if failing {
			return models.Settings{}, errors.New("database is locked")
		}
		return models.Settings{Metadata: models.SettingsMetadata{Desktop: desktop}}, nil
	}, nil)

	// Nothing has been read yet: the defaults every session ran under before
	// the choices existed, which the budget gate refuses to start a turn on.
	failing = true
	if got, err := launcher.Settings(context.Background()); err != nil || got.Isolation.Mode != "" || got.RequireExclusions || got.InlineChatKnowledge {
		t.Fatalf("cold failure = %+v, %v", got, err)
	}
	failing = false
	read, err := launcher.Settings(context.Background())
	if err != nil || read.Isolation.Mode != models.ClaudeIsolationNativeDefaults || !read.RequireExclusions {
		t.Fatalf("read = %+v, %v", read, err)
	}
	// A later failure must not revert the Owner's choice mid-run.
	failing = true
	kept, err := launcher.Settings(context.Background())
	if err != nil || kept.Isolation.Mode != models.ClaudeIsolationNativeDefaults || !kept.RequireExclusions {
		t.Fatalf("a read failure reverted the Owner's choices: %+v, %v", kept, err)
	}
	// A successful read replaces them.
	failing, desktop = false, models.DesktopSettings{}
	if got, _ := launcher.Settings(context.Background()); got.Isolation.Mode != "" || got.RequireExclusions {
		t.Fatalf("a new choice must replace the remembered one: %+v", got)
	}
}
