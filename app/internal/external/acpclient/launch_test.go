package acpclient

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

const excludedMeta = `|meta={"claudeCode":{"options":{"settings":{"skillOverrides":{"comfy":"off"}}}}}`

func runLaunch(t *testing.T, pool *Pool, dir, harness, resume string, launch agent.LaunchConfig) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var text string
	_, err := pool.Run(ctx, Prompt{
		Harness: harness, NativePath: filepath.Join(dir, strings.ToLower(harness)), Directory: dir,
		Text: "go", FollowUp: "again", Conversation: "chat", ResumeSessionID: resume, Launch: launch,
	}, func(update Update) { text += update.Text }, nil)
	return text, err
}

func excluding(t *testing.T, skills ...string) agent.LaunchConfig {
	t.Helper()
	launch, err := agent.ResolveLaunch(agent.Claude, false, agent.LaunchPreferences{ExcludedSkills: skills})
	if err != nil {
		t.Fatal(err)
	}
	return launch
}

// A Chat session gets the role's skill overrides through the adapter's
// settings option, on a new session and on a resumed one; native defaults send
// no _meta at all.
func TestACPLaunchCarriesSkillOverrides(t *testing.T) {
	dir := fakeAdapterDir(t, "Claude", "")
	text, err := runLaunch(t, newTestPool(t), dir, "Claude", "", excluding(t, "comfy"))
	if err != nil || text != "fresh|go"+excludedMeta {
		t.Fatalf("new session: %q, %v", text, err)
	}
	text, err = runLaunch(t, newTestPool(t), dir, "Claude", "old", excluding(t, "comfy"))
	if err != nil || text != "old|again"+excludedMeta {
		t.Fatalf("resumed session: %q, %v", text, err)
	}
	text, err = runLaunch(t, newTestPool(t), dir, "Claude", "", agent.LaunchConfig{})
	if err != nil || text != "fresh|go" {
		t.Fatalf("native defaults must send no overrides: %q, %v", text, err)
	}
}

// A live session keeps the skills it was created with, so a changed launch
// configuration never reuses it.
func TestACPLaunchChangeStartsANewSession(t *testing.T) {
	dir := fakeAdapterDir(t, "Claude", "")
	pool := newTestPool(t)
	if text, err := runLaunch(t, pool, dir, "Claude", "", agent.LaunchConfig{}); err != nil || text != "fresh|go" {
		t.Fatalf("first: %q, %v", text, err)
	}
	if text, err := runLaunch(t, pool, dir, "Claude", "", agent.LaunchConfig{}); err != nil || text != "fresh|again" {
		t.Fatalf("an unchanged launch must reuse the live session: %q, %v", text, err)
	}
	if text, err := runLaunch(t, pool, dir, "Claude", "", excluding(t, "comfy")); err != nil || text != "fresh|go"+excludedMeta {
		t.Fatalf("a changed launch reused a live session: %q, %v", text, err)
	}
}

// No Codex ACP equivalent is verified: an exclusion is refused before any
// adapter starts, never dropped.
func TestACPLaunchRefusesUnenforceableOverrides(t *testing.T) {
	dir := fakeAdapterDir(t, "Codex", "codex")
	pool := newTestPool(t)
	launch := agent.LaunchConfig{Kind: agent.Codex, Profile: agent.LaunchNative, ExcludedSkills: []string{"comfy"}}
	if _, err := runLaunch(t, pool, dir, "Codex", "", launch); !errors.Is(err, agent.ErrLaunchOverrideUnsupported) {
		t.Fatalf("a Codex exclusion must be refused: %v", err)
	}
	pool.mu.Lock()
	defer pool.mu.Unlock()
	if len(pool.owned) != 0 {
		t.Fatal("an adapter started for a refused launch")
	}
}
