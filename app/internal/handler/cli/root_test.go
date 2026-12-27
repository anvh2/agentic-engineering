package cli

import (
	"encoding/json"
	"flag"
	"slices"
	"strings"
	"testing"
)

func TestHelpIsPrintedForEveryLevel(t *testing.T) {
	cases := map[string][]string{
		"root":          {"--help"},
		"root word":     {"help"},
		"issue":         {"issue", "--help"},
		"version":       {"version", "--help"},
		"issue list":    {"issue", "list", "--help"},
		"issue get":     {"issue", "get", "-h"},
		"issue create":  {"issue", "create", "--help"},
		"issue update":  {"issue", "update", "--help"},
		"issue assign":  {"issue", "assign", "--help"},
		"issue comment": {"issue", "comment", "--help"},
		"project":       {"project", "--help"},
		"project get":   {"project", "get", "--help"},
		"agent":         {"agent", "-h"},
		"agent list":    {"agent", "list", "--help"},
	}
	for name, args := range cases {
		exit, stdout, _ := runWith(nil, args...)
		if exit != ExitOK || !strings.Contains(stdout, "Usage:") {
			t.Errorf("%s help: exit %d, %q", name, exit, stdout)
		}
	}
	_, issueHelp, _ := runWith(nil, "issue", "--help")
	for _, cmd := range issueCommands {
		if !strings.Contains(issueHelp, cmd.name) {
			t.Errorf("issue help omits %s", cmd.name)
		}
	}
	_, createHelp, _ := runWith(nil, "issue", "create", "--help")
	for _, flagName := range []string{"-title", "-description", "-project", "-priority", "-json", "-timeout"} {
		if !strings.Contains(createHelp, flagName) {
			t.Errorf("create help omits %s", flagName)
		}
	}
}

func TestUsageErrorsExitWithTwo(t *testing.T) {
	env := map[string]string{envSocket: "/nonexistent/antra.sock", envToken: "t"}
	cases := map[string][]string{
		"no command":       {},
		"unknown command":  {"deploy"},
		"no issue command": {"issue"},
		"no agent command": {"agent"},
		"unknown project":  {"project", "delete"},
		"unknown issue":    {"issue", "delete", "1"},
		"unknown flag":     {"issue", "list", "--owner", "me"},
		"missing id":       {"issue", "get"},
		"extra argument":   {"issue", "get", "1", "2"},
		"missing title":    {"issue", "create"},
		"empty update":     {"issue", "update", "1"},
		"missing assignee": {"issue", "assign", "1"},
		"missing body":     {"issue", "comment", "1"},
		"bad timeout":      {"issue", "list", "--timeout", "0s"},
		"bad version flag": {"version", "--nope"},
	}
	for name, args := range cases {
		if exit, _, _ := runWith(env, args...); exit != ExitUsage {
			t.Errorf("%s: exit %d", name, exit)
		}
	}
}

func TestMissingCredentialsAreReportedAsJSON(t *testing.T) {
	exit, stdout, _ := runWith(nil, "issue", "list", "--json")
	var envelope struct {
		Error Error `json:"error"`
	}
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
		t.Fatalf("stdout is not JSON: %q", stdout)
	}
	if exit != ExitUnavailable || envelope.Error.Code != CodeNotRunning || envelope.Error.Message == "" {
		t.Fatalf("exit %d, envelope %+v", exit, envelope)
	}
	exit, _, stderr := runWith(map[string]string{envSocket: "/tmp/x.sock"}, "issue", "list")
	if exit != ExitUnauthorized || !strings.Contains(stderr, envToken) {
		t.Fatalf("missing token: exit %d, %q", exit, stderr)
	}
}

func TestVersionNeedsNoServer(t *testing.T) {
	exit, stdout, _ := runWith(nil, "version")
	if exit != ExitOK || !strings.HasPrefix(stdout, "antra ") {
		t.Fatalf("version: %d %q", exit, stdout)
	}
	exit, stdout, _ = runWith(nil, "version", "--json")
	var build map[string]any
	if exit != ExitOK || json.Unmarshal([]byte(stdout), &build) != nil || build["revision"] == nil {
		t.Fatalf("version --json: %d %q", exit, stdout)
	}
}

func TestFlagsMayFollowPositionalArguments(t *testing.T) {
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "")
	body := fs.String("body", "", "")
	args, err := parse(fs, []string{"AEP-1", "--json", "--body", "hello world"})
	if err != nil || !slices.Equal(args, []string{"AEP-1"}) || !*jsonOut || *body != "hello world" {
		t.Fatalf("args %v, json %v, body %q, err %v", args, *jsonOut, *body, err)
	}
}

func TestCommandsAreTheCLIWordsOnly(t *testing.T) {
	if !slices.Equal(Commands, []string{"issue", "project", "agent", "role", "objective", "documents", "evidence", "owner", "knowledge", "repo", "guide", "version"}) {
		t.Fatalf("Commands = %v", Commands)
	}
}

// QA-012: a mistake in the command's own arguments is reported before the
// missing connection to Antra.
func TestArgumentMistakesAreReportedBeforeTheMissingConnection(t *testing.T) {
	for _, args := range [][]string{
		{"issue", "list", "--status", "WRONG"},
		{"issue", "update", "AEP-1", "--status", "WRONG"},
		{"issue", "update", "AEP-1", "--priority", "WRONG"},
		{"issue", "create", "--title", "t", "--priority", "WRONG"},
		{"issue", "create"},
	} {
		exit, _, stderr := runWith(nil, args...)
		if strings.Contains(stderr, envSocket) || exit == ExitUnavailable {
			t.Fatalf("%v: exit %d, %q; want the argument mistake", args, exit, stderr)
		}
		if !strings.Contains(stderr, "must be one of") && !strings.Contains(stderr, "--title is required") {
			t.Fatalf("%v: %q does not name the mistake", args, stderr)
		}
	}
}
