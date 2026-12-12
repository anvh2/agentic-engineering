package discovery

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const (
	appServerEnv    = "AE_TEST_APP_SERVER"
	configuredModel = "AE_TEST_CONFIGURED_MODEL"
)

// TestFakeAppServer is not a test. It is the fake Codex app server that the
// other tests launch. Like the real server, it answers nothing once its input
// has ended.
func TestFakeAppServer(t *testing.T) {
	if os.Getenv(appServerEnv) != "1" {
		return
	}
	ended := make(chan struct{})
	lines := make(chan string, 8)
	go func() {
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
		close(ended)
	}()
	for range 3 {
		<-lines
	}
	select {
	case <-ended:
		os.Exit(0)
	case <-time.After(200 * time.Millisecond):
	}
	fmt.Println(`{"id":2,"result":{"data":[{"id":"listed","model":"listed-model"},{"id":"secret","model":"secret-model","hidden":true}]}}`)
	fmt.Printf("{\"id\":3,\"result\":{\"config\":{\"model\":%q}}}\n", os.Getenv(configuredModel))
	<-ended
	os.Exit(0)
}

func fakeCodex(t *testing.T, configured string) string {
	t.Helper()
	binary, err := os.Executable()
	if err != nil {
		t.Fatalf("locate test binary: %v", err)
	}
	// The app launches the CLI with a clean environment, so the script sets it.
	script := fmt.Sprintf("#!/bin/sh\n%s=1 %s=%q exec %q -test.run='^TestFakeAppServer$'\n",
		appServerEnv, configuredModel, configured, binary)
	path := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatalf("write fake codex: %v", err)
	}
	return path
}

func TestResolveCodexModel(t *testing.T) {
	cases := []struct {
		name       string
		configured string
		requested  string
		want       string
		rejected   string
		fromConfig bool
	}{
		{name: "listed override", requested: "listed", want: "listed-model"},
		{name: "hidden override", requested: "secret-model", want: "secret-model"},
		{name: "unlisted override", requested: "gpt-unlisted", rejected: "gpt-unlisted"},
		{name: "default with listed configuration", configured: "listed-model", requested: "Default"},
		{name: "default without configuration", requested: "Default"},
		{
			name:       "default with unlisted configuration",
			configured: "gpt-unlisted",
			requested:  "Default",
			rejected:   "gpt-unlisted",
			fromConfig: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			got, err := ResolveCodexModel(ctx, fakeCodex(t, tc.configured), tc.requested)
			if tc.rejected == "" {
				if err != nil || got != tc.want {
					t.Fatalf("resolve = %q, %v; want %q", got, err, tc.want)
				}
				return
			}
			var unavailable *ModelUnavailableError
			if !errors.As(err, &unavailable) {
				t.Fatalf("error = %v, want ModelUnavailableError", err)
			}
			if unavailable.Requested != tc.rejected || unavailable.FromConfig != tc.fromConfig || !slices.Equal(unavailable.Available, []string{"listed-model"}) {
				t.Fatalf("unexpected rejection: %+v", unavailable)
			}
		})
	}
}
