package cli

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestGrantsResolveLiveTokensOnly(t *testing.T) {
	grants := NewGrants("/tmp/antra.sock")
	now := time.Unix(1_700_000_000, 0)
	grants.now = func() time.Time { return now }
	scope := Scope{AgentID: 3, AgentName: "dev", ProjectID: 4, Label: "chat"}
	creds, revoke := grants.Issue(scope, time.Minute)
	if creds.Socket != "/tmp/antra.sock" || len(creds.Token) < 43 {
		t.Fatalf("credentials = %+v", creds)
	}
	env := creds.Env()
	if env[envSocket] != creds.Socket || env[envToken] != creds.Token || len(env) != 2 {
		t.Fatalf("env = %v", env)
	}
	got, err := grants.Resolve(creds.Token)
	if err != nil || got != scope {
		t.Fatalf("resolve = %+v, %v", got, err)
	}
	for name, token := range map[string]string{"empty": "", "unknown": "abc", "too long": strings.Repeat("a", 200), "altered": creds.Token[:len(creds.Token)-1] + "x"} {
		if _, err := grants.Resolve(token); !errors.Is(err, errUnauthorized) {
			t.Errorf("%s token = %v", name, err)
		}
	}
	now = now.Add(time.Minute)
	if _, err := grants.Resolve(creds.Token); !errors.Is(err, errUnauthorized) {
		t.Fatalf("expired token = %v", err)
	}
	revoke()
	revoke()
	other, revokeOther := grants.Issue(scope, 0)
	defer revokeOther()
	if other.Token == creds.Token {
		t.Fatal("two grants share a token")
	}
	now = now.Add(DefaultGrantTTL - time.Second)
	if _, err := grants.Resolve(other.Token); err != nil {
		t.Fatalf("default TTL grant = %v", err)
	}
	grants.RevokeAll()
	if _, err := grants.Resolve(other.Token); !errors.Is(err, errUnauthorized) {
		t.Fatalf("after RevokeAll = %v", err)
	}
}

func TestGrantsAreSafeForConcurrentUse(t *testing.T) {
	grants := NewGrants("s")
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			creds, revoke := grants.Issue(Scope{AgentID: 1}, time.Hour)
			if _, err := grants.Resolve(creds.Token); err != nil {
				t.Error(err)
			}
			revoke()
			if _, err := grants.Resolve(creds.Token); err == nil {
				t.Error("revoked token resolved")
			}
		}()
	}
	wg.Wait()
}
