package scenario

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

//go:embed fixtures/*.json
var fixtures embed.FS

// SchemaVersion is the fixture format.
const SchemaVersion = "scenario/v1"

// Command is a shell command the simulated agent reports having run.
type Command struct {
	Command string `json:"command"`
	OK      bool   `json:"ok"`
}

// Criterion is one entry of a verification report.
type Criterion struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Evidence string `json:"evidence"`
	Command  string `json:"command,omitempty"`
}

// Outcome is a reviewer's verdict with its report.
type Outcome struct {
	Verdict      string      `json:"verdict"`
	Summary      string      `json:"summary"`
	Verification []Criterion `json:"verification"`
}

// Inspection is what a simulated reviewer looks at in its own worktree. A file
// that does not contain the text is a defect the reviewer finds for itself:
// the verdict comes from the inspected workspace, not from the script.
type Inspection struct {
	File     string `json:"file"`
	Contains string `json:"contains"`
}

// Fix applies Files only when the pulled review messages contain WhenFinding,
// so a revision without actionable findings cannot complete.
type Fix struct {
	WhenFinding string            `json:"whenFinding"`
	Files       map[string]string `json:"files"`
}

// Usage is simulated provider usage for one turn. Unset fields stay unknown.
type Usage struct {
	Input      *int64 `json:"input,omitempty"`
	CacheRead  *int64 `json:"cacheRead,omitempty"`
	CacheWrite *int64 `json:"cacheWrite,omitempty"`
	Output     *int64 `json:"output,omitempty"`
	Reasoning  *int64 `json:"reasoning,omitempty"`
}

// Turn is one simulated agent turn.
type Turn struct {
	ID       string `json:"id"`
	Duty     string `json:"duty"`  // ASSIGNEE or REVIEWER
	Phase    string `json:"phase"` // implement, review, revise
	Decision string `json:"decision"`
	Expect   Expect `json:"expect"`
	// Reads are knowledge documents the agent retrieves from the index it was shown.
	Reads    []string          `json:"reads,omitempty"`
	Files    map[string]string `json:"files,omitempty"`
	Fix      *Fix              `json:"fix,omitempty"`
	Commands []Command         `json:"commands,omitempty"`
	Handoff  string            `json:"handoff,omitempty"`
	Inspect  []Inspection      `json:"inspect,omitempty"`
	OnPass   *Outcome          `json:"onPass,omitempty"`
	OnDefect *Outcome          `json:"onDefect,omitempty"`
	Usage    *Usage            `json:"usage,omitempty"`
}

// Scenario is a complete reusable fixture.
type Scenario struct {
	Schema    string `json:"schema"`
	Name      string `json:"name"`
	Simulated bool   `json:"simulated"`
	Note      string `json:"note"`
	Turns     []Turn `json:"turns"`
}

// Load reads an embedded scenario fixture and refuses one that is not marked simulated.
func Load(name string) (Scenario, error) {
	raw, err := fixtures.ReadFile("fixtures/" + name + ".json")
	if err != nil {
		return Scenario{}, err
	}
	var sc Scenario
	if err := json.Unmarshal(raw, &sc); err != nil {
		return Scenario{}, fmt.Errorf("decode scenario %s: %w", name, err)
	}
	if sc.Schema != SchemaVersion || !sc.Simulated || len(sc.Turns) == 0 {
		return Scenario{}, fmt.Errorf("scenario %s must be %s, marked simulated, with turns", name, SchemaVersion)
	}
	return sc, nil
}

// PromptRecord is the context one simulated turn actually received, captured
// at the harness boundary. It holds synthetic fixture data only, so the full
// payload is kept for inspection. Native turns never get this.
type PromptRecord struct {
	Turn         string
	Duty, Phase  string
	Session      string
	NewSession   bool
	Fingerprint  string
	Instructions string
	Prompt       string
	Observed     Observed
	Violations   []Violation
	Read         []string
	Verdict      string
}

// Run is one queued scenario. It is safe for concurrent use.
type Run struct {
	mu      sync.Mutex
	records []*PromptRecord
	usage   map[string][4]int64 // native session -> running totals, for cumulative harnesses
}

// Records returns what each turn received, in turn order.
func (r *Run) Records() []PromptRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]PromptRecord, len(r.records))
	for i, rec := range r.records {
		out[i] = *rec
	}
	return out
}

// Violations returns every violation across turns.
func (r *Run) Violations() []Violation {
	var out []Violation
	for _, rec := range r.Records() {
		out = append(out, rec.Violations...)
	}
	return out
}

// Queue installs the scenario's turns on the fixture's adapters.
func Queue(f *execfixture.Fixture, sc Scenario) *Run {
	run := &Run{usage: map[string][4]int64{}}
	for _, turn := range sc.Turns {
		adapter := f.AssigneeAdapter()
		if turn.Duty == "REVIEWER" {
			adapter = f.ReviewerAdapter()
		}
		adapter.Queue(run.response(f, adapter.Kind(), turn))
	}
	return run
}

func (r *Run) response(f *execfixture.Fixture, kind agent.Kind, turn Turn) agentmock.Response {
	var (
		observed Observed
		record   *PromptRecord
		verdict  Outcome
		failed   []Violation
		events   []agent.Event
	)
	final := "[simulated] " + turn.Decision
	if turn.Duty != "REVIEWER" {
		final += "\n" + cmpOr(turn.Handoff, "Updated the files and checked them.")
	}
	return agentmock.Response{
		Result: agent.TurnResult{FinalText: final},
		Usage: func(spec agent.TurnSpec) []agent.Usage {
			return r.usageFor(kind, agentmock.SessionID(kind, spec), turn.Usage)
		},
		Observe: func(ctx context.Context, spec agent.TurnSpec) ([]agent.Event, error) {
			collaborator, err := f.Collaborate(ctx, spec)
			if err != nil {
				return nil, err
			}
			defer func() { _ = collaborator.Close() }()
			view, err := collaborator.Objective(ctx)
			if err != nil {
				return nil, err
			}
			messages, err := collaborator.Unread(ctx)
			if err != nil {
				return nil, err
			}
			observed = Observed{
				NewSession:   spec.NativeSessionID == "",
				Instructions: spec.Instructions,
				Prompt:       spec.Prompt,
				Description:  view.Description,
				Messages:     messages,
				Present:      present(spec, turn.Expect.Evidence),
			}
			violations := Check(turn.Expect, observed)
			if view.You.Duty != "" && !strings.EqualFold(string(view.You.Duty), turn.Duty) {
				violations = append(violations, Violation{MissingContext, "the turn runs as " + string(view.You.Duty) + ", the scenario expects " + turn.Duty})
			}
			failed = Fatal(violations)
			record = &PromptRecord{
				Turn:         turn.ID,
				Duty:         turn.Duty,
				Phase:        turn.Phase,
				Session:      agentmock.SessionID(kind, spec),
				NewSession:   observed.NewSession,
				Fingerprint:  Fingerprint(observed),
				Instructions: spec.Instructions,
				Prompt:       spec.Prompt,
				Observed:     observed,
				Violations:   violations,
			}
			events = []agent.Event{textEvent(kind, "[simulated decision summary] "+turn.Decision)}
			if len(failed) == 0 {
				events = append(events, r.readEvents(kind, spec, turn, record)...)
				for i, c := range turn.Commands {
					events = append(events, agentmock.CommandEvents(kind, 100+i*2, c.Command, c.OK)...)
				}
			}
			r.append(record)
			return events, nil
		},
		Do: func(ctx context.Context, spec agent.TurnSpec) error {
			if len(failed) > 0 {
				return fmt.Errorf("missing required context: %s", joinViolations(failed))
			}
			if turn.Duty == "REVIEWER" {
				verdict, _ = reviewOutcome(spec, turn)
				r.mu.Lock()
				record.Verdict = verdict.Verdict
				r.mu.Unlock()
				raw, err := json.Marshal(verdict.Verification)
				if err != nil {
					return err
				}
				return f.WithCollaborator(ctx, spec, func(c execfixture.Collaborator) error {
					return c.Review(ctx, collmodel.Verdict(verdict.Verdict), verdict.Summary, string(raw))
				})
			}
			files := turn.Files
			if turn.Fix != nil {
				if !strings.Contains(strings.Join(record.Observed.Messages, "\n"), turn.Fix.WhenFinding) {
					return fmt.Errorf("missing required context: no actionable review finding mentioning %q", turn.Fix.WhenFinding)
				}
				files = turn.Fix.Files
			}
			return execfixture.WriteFiles(spec, files)
		},
	}
}

func (r *Run) append(rec *PromptRecord) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, rec)
}

// reviewOutcome derives the verdict from the files the reviewer inspects.
func reviewOutcome(spec agent.TurnSpec, turn Turn) (Outcome, bool) {
	for _, in := range turn.Inspect {
		path, ok := resolve(spec, in.File)
		if !ok {
			continue
		}
		body, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(body), in.Contains) {
			if turn.OnDefect != nil {
				return *turn.OnDefect, true
			}
		}
	}
	if turn.OnPass == nil {
		return Outcome{Verdict: "APPROVED", Summary: "No blocking defect found."}, false
	}
	return *turn.OnPass, false
}

func resolve(spec agent.TurnSpec, name string) (string, bool) {
	index, file, ok := strings.Cut(name, "/")
	if !ok {
		return "", false
	}
	i, err := strconv.Atoi(index)
	dirs := append([]string{spec.Workdir}, spec.AddDirs...)
	if err != nil || i >= len(dirs) {
		return "", false
	}
	return filepath.Join(dirs[i], file), true
}

func present(spec agent.TurnSpec, names []string) []string {
	var out []string
	for _, name := range names {
		if path, ok := resolve(spec, name); ok {
			if _, err := os.Stat(path); err == nil {
				out = append(out, name)
			}
		}
	}
	return out
}

func joinViolations(vs []Violation) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = v.String()
	}
	return strings.Join(parts, "; ")
}

func cmpOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func (r *Run) usageFor(kind agent.Kind, session string, u *Usage) []agent.Usage {
	if u == nil {
		return nil
	}
	out := agent.Usage{
		Provider:             kind,
		Model:                "agentmock-simulated",
		UncachedInput:        u.Input,
		CacheRead:            u.CacheRead,
		CacheWrite:           u.CacheWrite,
		Output:               u.Output,
		Reasoning:            u.Reasoning,
		NormalizationVersion: agent.NormalizationVersion,
	}
	if kind == agent.Codex {
		// Codex reports session totals, so a later turn of the same session
		// reports everything so far; the application differences it back.
		r.mu.Lock()
		total := r.usage[session]
		for i, v := range []*int64{u.Input, u.CacheRead, u.CacheWrite, u.Output} {
			if v != nil {
				total[i] += *v
			}
		}
		r.usage[session] = total
		r.mu.Unlock()
		in, cr, cw, o := total[0], total[1], total[2], total[3]
		out.UncachedInput, out.CacheRead, out.CacheWrite, out.Output = &in, &cr, &cw, &o
		out.SessionCumulative = true
	}
	return []agent.Usage{out}
}

func textEvent(kind agent.Kind, text string) agent.Event {
	var raw []byte
	if kind == agent.Codex {
		raw, _ = json.Marshal(map[string]any{"type": "item.completed", "item": map[string]any{"type": "agent_message", "text": text}})
		return agent.Event{Type: "item.completed", Raw: raw}
	}
	raw, _ = json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"content": []map[string]any{{"type": "text", "text": text}}}})
	return agent.Event{Type: "assistant", Raw: raw}
}

// readEvents emit a read of each requested document, but only for documents
// the index the agent was shown actually lists: knowledge that was not
// discoverable cannot be read, and a read is only recorded from a real call.
func (r *Run) readEvents(kind agent.Kind, spec agent.TurnSpec, turn Turn, rec *PromptRecord) []agent.Event {
	index := rec.Instructions + "\n" + rec.Prompt
	directory := ""
	if _, after, ok := strings.Cut(rec.Prompt, "On-demand knowledge is available for this turn in: "); ok {
		directory, _, _ = strings.Cut(after, "\n")
	}
	paths := map[string]string{}
	for _, line := range strings.Split(index, "\n") {
		parts := strings.Split(line, " | ")
		if len(parts) >= 5 {
			paths[strings.TrimPrefix(strings.TrimSpace(parts[0]), "- ")] = strings.TrimSpace(parts[len(parts)-1])
		}
	}
	var events []agent.Event
	for i, id := range turn.Reads {
		relative, ok := paths[id]
		if !ok {
			rec.Violations = append(rec.Violations, Violation{MissingContext, "cannot read knowledge " + id + ": not in the index"})
			continue
		}
		// The index names the resolved path; a relative one is still joined for older prompts.
		path := relative
		if !filepath.IsAbs(path) {
			path = filepath.Join(strings.TrimSpace(directory), relative)
		}
		events = append(events, readEvent(kind, 200+i*2, "read-"+id, path)...)
		rec.Read = append(rec.Read, id)
	}
	return events
}

func readEvent(kind agent.Kind, seq int, id, path string) []agent.Event {
	encode := func(seq int, name string, value map[string]any) agent.Event {
		raw, _ := json.Marshal(value)
		return agent.Event{Seq: seq, Type: name, Raw: raw}
	}
	if kind == agent.Codex {
		zero := 0
		return []agent.Event{encode(seq, "item.completed", map[string]any{"type": "item.completed", "item": map[string]any{
			"id": id, "type": "command_execution", "command": "cat " + path, "status": "completed", "exit_code": zero}})}
	}
	return []agent.Event{
		encode(seq, "assistant", map[string]any{"type": "assistant", "message": map[string]any{"id": "msg-" + id, "content": []map[string]any{
			{"type": "tool_use", "id": id, "name": "Read", "input": map[string]any{"file_path": path}}}}}),
		encode(seq+1, "user", map[string]any{"type": "user", "message": map[string]any{"content": []map[string]any{
			{"type": "tool_result", "tool_use_id": id, "content": "ok"}}}}),
	}
}
