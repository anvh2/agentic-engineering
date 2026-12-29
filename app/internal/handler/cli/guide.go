package cli

import (
	"embed"
	"fmt"
	"io"
	"io/fs"
	"sort"
	"strings"
	"text/tabwriter"
)

// guides are Antra's own playbooks for working in Antra: how every role finds
// context, and how a Lead plans, orchestrates and integrates. They ship with the binary and are read on
// demand, so a session's first prompt stays short. Engineering knowledge is
// separate (antra knowledge) and owner-approved; these never override it.
//
//go:embed guides/*.md
var guides embed.FS

// guideTopics lists the topics with the line that describes each.
var guideTopics = map[string]string{
	"context-discovery":  "Find decisions, outcomes and code for a task; what to record (every role)",
	"lead-planning":      "Classify a request, create its objective, write a light plan, change it",
	"lead-orchestration": "Size and brief issues, assign them, run, react to objective events, finish",
	"lead-integration":   "Bring a reviewed change into the target branch and have Antra verify it",
}

const guideUsage = `Usage:
  antra guide            List the guides
  antra guide <topic>    Print a guide

Guides are Antra's playbooks for working in Antra. Read the one you need when
you need it; engineering knowledge (antra knowledge) still applies.
`

func runGuide(args []string, env IO) int {
	if len(args) > 0 && isHelp(args[0]) {
		fmt.Fprint(env.Stdout, guideUsage)
		return ExitOK
	}
	if len(args) == 0 {
		printGuides(env)
		return ExitOK
	}
	if len(args) > 1 {
		fmt.Fprintf(env.Stderr, "antra: guide takes one topic\n\n%s", guideUsage)
		return ExitUsage
	}
	topic := strings.TrimSpace(strings.TrimSuffix(args[0], ".md"))
	if _, ok := guideTopics[topic]; !ok {
		fmt.Fprintf(env.Stderr, "antra: no guide %q\n\n", topic)
		printGuidesTo(env.Stderr)
		return ExitNotFound
	}
	body, err := fs.ReadFile(guides, "guides/"+topic+".md")
	if err != nil {
		fmt.Fprintf(env.Stderr, "antra: read guide %s: %v\n", topic, err)
		return ExitFailure
	}
	fmt.Fprint(env.Stdout, string(body))
	return ExitOK
}

func printGuides(env IO) { printGuidesTo(env.Stdout) }

func printGuidesTo(w io.Writer) {
	topics := make([]string, 0, len(guideTopics))
	for topic := range guideTopics {
		topics = append(topics, topic)
	}
	sort.Strings(topics)
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "TOPIC\tWHAT IT COVERS")
	for _, topic := range topics {
		fmt.Fprintf(tw, "%s\t%s\n", topic, guideTopics[topic])
	}
	_ = tw.Flush()
}
