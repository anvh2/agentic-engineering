package repository

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

// fakeProvider is a provider whose behaviour the test chooses. The script gets
// the input file as $1, a scratch directory as $2 and records its processes in
// $2/pids.
func fakeProvider(t *testing.T, script string) (Navigator, string) {
	t.Helper()
	bin, scratch := t.TempDir(), t.TempDir()
	write(t, bin, "fakels", "#!/bin/sh\nfile=$1\nscratch=$2\necho $$ >> \"$scratch/pids\"\n"+script+"\n")
	if err := os.Chmod(filepath.Join(bin, "fakels"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	command := Command{Args: []string{"{file}", scratch}, Line: regexp.MustCompile(goplsLocation + `$`)}
	provider := Provider{
		Language:     "Fake",
		Marker:       "fake.mod",
		Extensions:   []string{".fake"},
		Executable:   "fakels",
		CacheFailure: regexp.MustCompile(`no cache here`),
		Commands: map[Operation]Command{
			References:   command,
			Symbols:      {Args: command.Args, Line: command.Line},
			SymbolSearch: {Args: []string{"{query}", scratch}, Line: command.Line},
		},
	}
	return Navigator{Providers: []Provider{provider}}, scratch
}

func fakeRepository(t *testing.T) string {
	t.Helper()
	return newRepository(t, map[string]string{"mod/fake.mod": "", "mod/pkg/a.fake": "a\n", "mod/pkg/b.fake": "b\n", "plain.txt": "x"})
}

func references(root string) NavRequest {
	return NavRequest{Operation: References, Dir: filepath.Join(root, "mod"), Target: "pkg/a.fake:1:1"}
}

func TestNavigationListsAtMostTheLimitAndCountsTheRest(t *testing.T) {
	root := fakeRepository(t)
	navigator, scratch := fakeProvider(t, `i=0; while [ $i -lt 250 ]; do i=$((i+1)); echo "$file:$i:1-2"; done; echo /etc/hosts:1:1-2`)
	result, err := navigator.Navigate(context.Background(), references(root))
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Locations) != MaxLocations || result.Omitted != 150 || result.Outside != 1 || result.Stopped {
		t.Fatalf("listed %d, omitted %d, outside %d, stopped %t", len(result.Locations), result.Omitted, result.Outside, result.Stopped)
	}
	want := Location{
		Path:      "mod/pkg/a.fake",
		Line:      1,
		Column:    1,
		EndLine:   1,
		EndColumn: 2,
	}
	if result.Locations[0] != want {
		t.Fatalf("first location = %+v", result.Locations[0])
	}
	for _, asJSON := range []bool{false, true} {
		limited := references(root)
		limited.JSON = asJSON
		answer, err := navigator.Navigate(context.Background(), limited)
		if err != nil {
			t.Fatal(err)
		}
		if size := len(answer.Encode(asJSON)); size > MaxNavBytes {
			t.Errorf("json=%t: %d bytes", asJSON, size)
		}
	}
	gone(t, filepath.Join(scratch, "pids"), 3)
}

func TestNavigationKeepsLongLocationsWithinTheByteLimit(t *testing.T) {
	long := strings.Repeat("deeply-nested-directory/", 8) + "a.fake"
	root := newRepository(t, map[string]string{"fake.mod": "", long: "a\n"})
	navigator, _ := fakeProvider(t, `i=0; while [ $i -lt 90 ]; do i=$((i+1)); echo "$file:$i:1-2"; done`)
	for _, asJSON := range []bool{false, true} {
		result, err := navigator.Navigate(context.Background(), NavRequest{Operation: References, Dir: root, Target: long + ":1:1", JSON: asJSON})
		if err != nil {
			t.Fatal(err)
		}
		if size := len(result.Encode(asJSON)); size > MaxNavBytes {
			t.Errorf("json=%t: %d bytes", asJSON, size)
		}
		if result.Omitted == 0 || len(result.Locations)+result.Omitted != 90 {
			t.Errorf("json=%t: listed %d and omitted %d of 90", asJSON, len(result.Locations), result.Omitted)
		}
	}
}

func TestAProviderThatNeverStopsPrintingIsStoppedWithItsProcesses(t *testing.T) {
	root := fakeRepository(t)
	navigator, scratch := fakeProvider(t, `sleep 300 & echo $! >> "$scratch/pids"; exec yes "$file:1:1-2"`)
	started := time.Now()
	result, err := navigator.Navigate(context.Background(), references(root))
	if err != nil {
		t.Fatal(err)
	}
	if !result.Stopped || len(result.Locations) != MaxLocations || !strings.Contains(result.Encode(false), "truncated: the provider was stopped") {
		t.Fatalf("stopped %t, listed %d", result.Stopped, len(result.Locations))
	}
	if elapsed := time.Since(started); elapsed > 30*time.Second {
		t.Fatalf("stopped only after %s", elapsed)
	}
	gone(t, filepath.Join(scratch, "pids"), 2)
}

func TestNoProcessIsLeftAfterSuccessTimeoutOrCancellation(t *testing.T) {
	root := fakeRepository(t)
	background := `sleep 300 >/dev/null 2>&1 </dev/null & echo $! >> "$scratch/pids"` + "\n"

	navigator, scratch := fakeProvider(t, background+`echo "$file:1:1-2"`)
	if result, err := navigator.Navigate(context.Background(), references(root)); err != nil || len(result.Locations) != 1 {
		t.Fatalf("success: %+v, %v", result, err)
	}
	gone(t, filepath.Join(scratch, "pids"), 2)

	// A child that ignores the signals that ask it to stop.
	stubborn := `(trap '' INT TERM HUP; exec sleep 300) & echo $! >> "$scratch/pids"` + "\n"
	navigator, scratch = fakeProvider(t, stubborn+`trap '' INT TERM; echo "$file:1:1-2"; wait`)
	navigator.Timeout = time.Second
	started := time.Now()
	_, err := navigator.Navigate(context.Background(), references(root))
	if !errors.Is(err, ErrTimeout) || !strings.Contains(err.Error(), "rg") {
		t.Fatalf("timeout: err = %v", err)
	}
	if elapsed := time.Since(started); elapsed > 10*time.Second {
		t.Fatalf("the timeout took %s", elapsed)
	}
	gone(t, filepath.Join(scratch, "pids"), 2)

	navigator, scratch = fakeProvider(t, stubborn+`wait`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := navigator.Navigate(ctx, references(root))
		done <- err
	}()
	awaitLines(t, filepath.Join(scratch, "pids"), 2)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: err = %v", err)
	}
	gone(t, filepath.Join(scratch, "pids"), 2)
}

func TestTheProviderDoesNotSeeAntraTokens(t *testing.T) {
	root := fakeRepository(t)
	const secret = "antra-secret-value"
	for _, name := range []string{"ANTRA_CLI_TOKEN", "ANTRA_CLI_SOCKET", agent.TokenEnv} {
		t.Setenv(name, secret+"-"+name)
	}
	t.Setenv("PASSED_THROUGH", "expected-value")
	navigator, scratch := fakeProvider(t, `env > "$scratch/env"; env; env >&2; exit 3`)
	navigator.Providers[0].Env = []string{"PASSED_THROUGH"}
	navigator.Providers[0].Set = map[string]string{"SET_BY_PROVIDER": "set-value"}
	_, err := navigator.Navigate(context.Background(), references(root))
	if !errors.Is(err, ErrProvider) {
		t.Fatalf("err = %v", err)
	}
	seen, readErr := os.ReadFile(filepath.Join(scratch, "env"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	if !strings.Contains(string(seen), "expected-value") || !strings.Contains(string(seen), "SET_BY_PROVIDER=set-value") {
		t.Fatal("a variable the provider names or sets did not reach it")
	}
	if strings.Contains(string(seen), secret) || strings.Contains(err.Error(), secret) {
		t.Fatalf("a token reached the provider or the error: %v", err)
	}
}

func TestNavigationRefusesArgumentsThatLeaveTheWorktree(t *testing.T) {
	root := fakeRepository(t)
	outside := newRepository(t, map[string]string{"fake.mod": "", "o.fake": "o\n"})
	git(t, root, "worktree", "add", "--quiet", "--detach", filepath.Join(root, ".worktrees", "other"))
	for name, target := range map[string]string{
		"mod/file.fake": filepath.Join(outside, "o.fake"),
		"mod/dir":       outside,
		"mod/tree":      filepath.Join(root, ".worktrees", "other"),
	} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	navigator, scratch := fakeProvider(t, `echo "$file:1:1-2"`)
	for _, target := range []string{
		"file.fake:1:1", "dir/o.fake:1:1", "tree/mod/pkg/a.fake:1:1", "../../" + filepath.Base(outside) + "/o.fake:1:1",
		filepath.Join(outside, "o.fake") + ":1:1", "../.worktrees/other/mod/pkg/a.fake:1:1", "pkg:1:1", "missing.fake:1:1",
	} {
		request := references(root)
		request.Target = target
		if _, err := navigator.Navigate(context.Background(), request); !errors.Is(err, ErrTarget) {
			t.Errorf("%s: err = %v, want ErrTarget", target, err)
		}
	}
	if _, err := os.Stat(filepath.Join(scratch, "pids")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the provider ran for a refused argument")
	}
	for _, target := range []string{"pkg/a.fake", "pkg/a.fake:0:1", "pkg/a.fake:1:x", ":1:1"} {
		request := references(root)
		request.Target = target
		if _, err := navigator.Navigate(context.Background(), request); !errors.Is(err, ErrUsage) {
			t.Errorf("%s: err = %v, want ErrUsage", target, err)
		}
	}
}

func TestNavigationTakesSecretsOutOfPaths(t *testing.T) {
	secret := "gh" + "p_" + strings.Repeat("Z", 40)
	root := fakeRepository(t)
	write(t, root, "mod/pkg/"+secret+".fake", "x\n")
	navigator, _ := fakeProvider(t, `echo "$(dirname "$file")/`+secret+`.fake:1:1-2"`)
	result, err := navigator.Navigate(context.Background(), references(root))
	if err != nil || len(result.Locations) != 1 {
		t.Fatalf("locations = %+v, %v", result.Locations, err)
	}
	if path := result.Locations[0].Path; strings.Contains(path, secret) || !strings.Contains(path, "REDACTED") {
		t.Fatal("a secret in a file name was shown")
	}
}

func TestLocationsThroughLinksOutOfTheWorktreeAreOnlyCounted(t *testing.T) {
	root := fakeRepository(t)
	outside := t.TempDir()
	write(t, outside, "o.fake", "o\n")
	if err := os.Symlink(filepath.Join(outside, "o.fake"), filepath.Join(root, "mod", "out.fake")); err != nil {
		t.Fatal(err)
	}
	navigator, _ := fakeProvider(t, `dir=$(dirname "$file"); echo "$dir/../out.fake:1:1-2"; echo "$dir/b.fake:2:3-4:5"; echo "$dir/gone.fake:1:1"; echo "not a location"`)
	result, err := navigator.Navigate(context.Background(), references(root))
	if err != nil {
		t.Fatal(err)
	}
	want := []Location{{
		Path:      "mod/pkg/b.fake",
		Line:      2,
		Column:    3,
		EndLine:   4,
		EndColumn: 5,
	}}
	if !slices.Equal(result.Locations, want) || result.Outside != 2 {
		t.Fatalf("locations = %+v, outside = %d", result.Locations, result.Outside)
	}
}

func TestAFileReplacedDuringTheRunIsRefused(t *testing.T) {
	root := fakeRepository(t)
	outside := t.TempDir()
	write(t, outside, "o.fake", "o\n")
	navigator, _ := fakeProvider(t, `ln -sf "`+filepath.Join(outside, "o.fake")+`" "$file"; echo "$file:1:1-2"`)
	request := references(root)
	request.Operation, request.Target = Symbols, "pkg/a.fake"
	if _, err := navigator.Navigate(context.Background(), request); !errors.Is(err, ErrTarget) {
		t.Fatalf("err = %v, want ErrTarget", err)
	}
}

func TestProviderFailuresNameTextSearch(t *testing.T) {
	root := fakeRepository(t)
	cases := map[string]struct {
		script string
		want   error
		detail string
	}{
		"failure":            {`echo "fakels: no identifier here" >&2; exit 2`, ErrProvider, "no identifier here"},
		"silent failure":     {`exit 1`, ErrProvider, "no reason"},
		"unreadable output":  {`echo "something else"`, ErrProvider, "could not read"},
		"build cache":        {`echo "no cache here" >&2; exit 1`, ErrBuildCache, "GOCACHE"},
		"build cache silent": {`echo "no cache here" >&2`, ErrBuildCache, "GOCACHE"},
	}
	for name, c := range cases {
		navigator, _ := fakeProvider(t, c.script)
		_, err := navigator.Navigate(context.Background(), references(root))
		if !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.detail) || !strings.Contains(err.Error(), "rg") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	navigator, _ := fakeProvider(t, `true`)
	if result, err := navigator.Navigate(context.Background(), references(root)); err != nil || len(result.Locations) != 0 {
		t.Errorf("no result: %+v, %v", result, err)
	}
	navigator.Providers[0].Executable = "no-such-provider-installed"
	_, err := navigator.Navigate(context.Background(), references(root))
	if !errors.Is(err, ErrProviderMissing) || !strings.Contains(err.Error(), "rg") {
		t.Errorf("missing provider: err = %v", err)
	}
	other := NavRequest{Operation: References, Dir: root, Target: "plain.txt:1:1"}
	if _, err := navigator.Navigate(context.Background(), other); !errors.Is(err, ErrNoProvider) {
		t.Errorf("no provider: err = %v", err)
	}
}

func TestSymbolSearchRunsInTheOnlyModuleOrTheCallers(t *testing.T) {
	root := fakeRepository(t)
	navigator, scratch := fakeProvider(t, `pwd > "$scratch/dir"`)
	search := NavRequest{Operation: SymbolSearch, Dir: root, Query: "Greet"}
	ran := func() string {
		t.Helper()
		if _, err := navigator.Navigate(context.Background(), search); err != nil {
			t.Fatal(err)
		}
		content, err := os.ReadFile(filepath.Join(scratch, "dir"))
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(content))
	}
	if dir := ran(); dir != filepath.Join(root, "mod") {
		t.Fatalf("the only module: ran in %s", dir)
	}
	write(t, root, "second/fake.mod", "")
	if _, err := navigator.Navigate(context.Background(), search); !errors.Is(err, ErrNoProvider) || !strings.Contains(err.Error(), "several") {
		t.Fatalf("two modules: err = %v", err)
	}
	search.Dir = filepath.Join(root, "mod", "pkg")
	if dir := ran(); dir != filepath.Join(root, "mod") {
		t.Fatalf("the caller's module: ran in %s", dir)
	}
	for _, query := range []string{"", "  ", "-remote=auto"} {
		search.Query = query
		if _, err := navigator.Navigate(context.Background(), search); !errors.Is(err, ErrUsage) {
			t.Errorf("query %q: err = %v", query, err)
		}
	}
}

const goFixture = `package fix

// Greeter greets.
type Greeter interface {
	Greet(name string) string
}

type English struct{}

func (English) Greet(name string) string { return "hi " + name }

func Use(g Greeter) string { return g.Greet("x") }
`

func goplsRepository(t *testing.T) string {
	t.Helper()
	if _, err := agent.LookPath("gopls"); err != nil {
		t.Skip("gopls is not installed (AEP-7: navigation tests that need the real provider)")
	}
	return newRepository(t, map[string]string{
		"svc/go.mod": "module example.com/fix\n\ngo 1.24\n",
		"svc/a.go":   goFixture,
		"svc/b.go":   "package fix\n\nfunc Again() string { return Use(English{}) }\n",
	})
}

func TestGoplsNavigatesAFixtureModule(t *testing.T) {
	root := goplsRepository(t)
	navigator := Navigator{Providers: Providers()}
	use := Location{
		Path:      "svc/a.go",
		Line:      12,
		Column:    6,
		EndLine:   12,
		EndColumn: 9,
	}
	cases := map[string]struct {
		request NavRequest
		want    []Location
	}{
		"definition": {
			NavRequest{Operation: Definition, Target: "b.go:3:30"},
			[]Location{use},
		},
		"references": {
			NavRequest{Operation: References, Target: "a.go:12:6"},
			[]Location{{
				Path:      "svc/b.go",
				Line:      3,
				Column:    30,
				EndLine:   3,
				EndColumn: 33,
			}},
		},
		"implementations": {
			NavRequest{Operation: Implementations, Target: "a.go:4:6"},
			[]Location{{
				Path:      "svc/a.go",
				Line:      8,
				Column:    6,
				EndLine:   8,
				EndColumn: 13,
			}},
		},
		"symbols": {
			NavRequest{Operation: Symbols, Target: "a.go"},
			[]Location{
				{
					Path:      "svc/a.go",
					Line:      4,
					Column:    6,
					EndLine:   4,
					EndColumn: 13,
					Name:      "Greeter",
					Kind:      "Interface",
				},
				{
					Path:      "svc/a.go",
					Line:      5,
					Column:    2,
					EndLine:   5,
					EndColumn: 7,
					Name:      "Greeter.Greet",
					Kind:      "Method",
				},
				{
					Path:      "svc/a.go",
					Line:      8,
					Column:    6,
					EndLine:   8,
					EndColumn: 13,
					Name:      "English",
					Kind:      "Struct",
				},
				{
					Path:      "svc/a.go",
					Line:      10,
					Column:    16,
					EndLine:   10,
					EndColumn: 21,
					Name:      "(English).Greet",
					Kind:      "Method",
				},
				{
					Path:      "svc/a.go",
					Line:      12,
					Column:    6,
					EndLine:   12,
					EndColumn: 9,
					Name:      "Use",
					Kind:      "Function",
				},
			},
		},
	}
	for name, c := range cases {
		c.request.Dir = filepath.Join(root, "svc")
		result, err := navigator.Navigate(context.Background(), c.request)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !slices.Equal(result.Locations, c.want) || result.Worktree != root {
			t.Errorf("%s = %+v", name, result.Locations)
		}
	}

	// Symbol search from the root finds the only module; matches in other
	// modules, such as the standard library, are counted only.
	result, err := navigator.Navigate(context.Background(), NavRequest{Operation: SymbolSearch, Dir: root, Query: "Greeter", JSON: true})
	if err != nil {
		t.Fatal(err)
	}
	want := Location{
		Path:      "svc/a.go",
		Line:      4,
		Column:    6,
		EndLine:   4,
		EndColumn: 13,
		Name:      "Greeter",
		Kind:      "Interface",
	}
	if !slices.Contains(result.Locations, want) {
		t.Errorf("symbol search = %+v", result.Locations)
	}
	if !json.Valid([]byte(result.Encode(true))) {
		t.Error("invalid JSON")
	}
}

// gopls starts a telemetry process in a session of its own, which no group
// signal reaches, unless GO_TELEMETRY_CHILD says not to. A value it does not
// know makes it refuse to start, which shows that the installed gopls reads it.
func TestGoplsHonorsTheSwitchThatKeepsItsTelemetryProcessFromStarting(t *testing.T) {
	root := goplsRepository(t)
	providers := Providers()
	if providers[0].Set["GO_TELEMETRY_CHILD"] != "2" {
		t.Fatalf("the Go provider does not switch the telemetry process off: %v", providers[0].Set)
	}
	providers[0].Set = map[string]string{"GO_TELEMETRY_CHILD": "unknown"}
	_, err := Navigator{Providers: providers}.Navigate(context.Background(), NavRequest{Operation: Symbols, Dir: filepath.Join(root, "svc"), Target: "a.go"})
	if !errors.Is(err, ErrProvider) || !strings.Contains(err.Error(), "GO_TELEMETRY_CHILD") {
		t.Fatalf("gopls no longer reads GO_TELEMETRY_CHILD: %v", err)
	}
}

func TestGoplsWithoutAWritableBuildCacheSaysSo(t *testing.T) {
	root := goplsRepository(t)
	blocker := filepath.Join(t.TempDir(), "file")
	write(t, filepath.Dir(blocker), "file", "")
	// A cache below a file cannot be created by anyone.
	t.Setenv("GOCACHE", filepath.Join(blocker, "cache"))
	navigator := Navigator{Providers: Providers()}
	_, err := navigator.Navigate(context.Background(), NavRequest{Operation: References, Dir: filepath.Join(root, "svc"), Target: "a.go:12:6"})
	if !errors.Is(err, ErrBuildCache) || !strings.Contains(err.Error(), "GOCACHE") || !strings.Contains(err.Error(), "rg") {
		t.Fatalf("err = %v", err)
	}
}
