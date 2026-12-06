package remote

import (
	"errors"
	"testing"
)

func TestParseRepository(t *testing.T) {
	valid := map[string]Repository{
		"https://github.com/anvh2/agentic-engineering":      {Owner: "anvh2", Name: "agentic-engineering"},
		"https://github.com/anvh2/agentic-engineering.git":  {Owner: "anvh2", Name: "agentic-engineering"},
		"https://github.com/anvh2/agentic-engineering.git/": {Owner: "anvh2", Name: "agentic-engineering"},
		"git@github.com:anvh2/agentic-engineering.git":      {Owner: "anvh2", Name: "agentic-engineering"},
		"ssh://git@github.com/anvh2/engineering-knowledge":  {Owner: "anvh2", Name: "engineering-knowledge"},
		"  https://github.com/org/repo.name_x  ":            {Owner: "org", Name: "repo.name_x"},
	}
	for raw, want := range valid {
		got, err := ParseRepository(raw)
		if err != nil || got != want {
			t.Errorf("ParseRepository(%q) = %+v, %v; want %+v", raw, got, err, want)
		}
	}
	invalid := []string{
		"",
		"/Users/me/repo",
		"https://gitlab.com/org/repo",
		"https://github.com.evil.example/org/repo",
		"http://github.com/org/repo",
		"https://token:x-oauth@github.com/org/repo",
		"git@gitlab.com:org/repo.git",
		"https://github.com/org",
		"https://github.com/org/repo/extra",
		"https://github.com/-org/repo",
		"file:///tmp/remote.git",
	}
	for _, raw := range invalid {
		if _, err := ParseRepository(raw); !errors.Is(err, ErrUnsupported) {
			t.Errorf("ParseRepository(%q) error = %v, want ErrUnsupported", raw, err)
		}
	}
}

func TestRepositoryString(t *testing.T) {
	if got := (Repository{Owner: "o", Name: "n"}).String(); got != "o/n" {
		t.Fatalf("String() = %q", got)
	}
}
