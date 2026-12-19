package agent

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// IsolationMode is the Owner's choice of how far Antra narrows a native
// Claude session. It never touches permissions, the sandbox, authentication
// or approvals: those are not options.
type IsolationMode = models.ClaudeIsolation

const (
	// IsolationOptimized applies every lever. It is the default and equals
	// the STRICT/1 set that every Claude session ran under before the choice
	// existed, so an upgrade keeps the Owner's behavior.
	IsolationOptimized = models.ClaudeIsolationOptimized
	// IsolationNativeDefaults applies no lever: the session loads what the
	// native harness loads on its own.
	IsolationNativeDefaults = models.ClaudeIsolationNativeDefaults
	// IsolationCustom applies only the levers the Owner selected.
	IsolationCustom = models.ClaudeIsolationCustom
)

// Lever is one native capability Antra can narrow for a Claude session. Each
// maps to a documented Claude Code flag setting or denied tool; none reads or
// changes the Owner's own settings files.
type Lever string

const (
	LeverAutoMemory   Lever = "auto-memory"
	LeverConnectors   Lever = "claude-ai-connectors"
	LeverSkillListing Lever = "skill-listing"
	LeverSubagents    Lever = "native-subagents"
	LeverHostTools    Lever = "host-only-tools"
)

// customIsolationVersion changes when a lever's effect changes, so a session
// started under another effect is not resumed.
const customIsolationVersion = "CUSTOM/1"

var allLevers = []Lever{LeverAutoMemory, LeverConnectors, LeverSkillListing, LeverSubagents, LeverHostTools}

// hostOnlyTools serve a host Antra is not: the /loop pacer, messaging other
// local sessions, and a host review panel.
var hostOnlyTools = []string{"ListAgents", "ReportFindings", "ScheduleWakeup"}

// IsolationChoice is what the Owner selected. The zero value is Optimized.
type IsolationChoice struct {
	Mode   IsolationMode `json:"mode,omitempty"`
	Levers []Lever       `json:"levers,omitempty"`
}

// LaunchSettings are the Owner's stored choices that shape every launch.
type LaunchSettings struct {
	Isolation IsolationChoice
	// RequireExclusions makes a saved skill exclusion a requirement: a harness
	// that cannot enforce it refuses the launch instead of reporting it.
	RequireExclusions bool
	// InlineChatKnowledge puts the mandatory knowledge in a chat session's
	// first message instead of leaving the agent to read it.
	InlineChatKnowledge bool
}

// SettingsOf reads the Owner's stored launch settings.
func SettingsOf(desktop models.DesktopSettings) LaunchSettings {
	choice := IsolationChoice{Mode: desktop.ClaudeIsolation}
	for _, name := range desktop.ClaudeIsolationLevers {
		choice.Levers = append(choice.Levers, Lever(name))
	}
	return LaunchSettings{Isolation: choice, RequireExclusions: desktop.RequireSkillExclusions, InlineChatKnowledge: desktop.InlineChatKnowledge}
}

// Validate reports whether the choice names a known mode and levers.
func (c IsolationChoice) Validate() error {
	_, err := c.resolve()
	return err
}

// resolve returns the levers the choice applies, sorted and without
// duplicates, or an error for an unknown mode or lever.
func (c IsolationChoice) resolve() ([]Lever, error) {
	switch c.Mode {
	case "", IsolationOptimized:
		return slices.Clone(allLevers), nil
	case IsolationNativeDefaults:
		return nil, nil
	case IsolationCustom:
		for _, lever := range c.Levers {
			if !slices.Contains(allLevers, lever) {
				return nil, fmt.Errorf("%w: isolation lever %q", ErrInvalidLaunchOverride, lever)
			}
		}
		return slices.Compact(slices.Sorted(slices.Values(c.Levers))), nil
	}
	return nil, fmt.Errorf("%w: isolation mode %q", ErrInvalidLaunchOverride, c.Mode)
}

// isolationToken is the part of the launch fingerprint that names the
// isolation. The full set keeps the STRICT/1 name and no lever keeps the
// native name, so sessions started before the choice existed still match.
func isolationToken(levers []Lever) string {
	switch len(levers) {
	case 0:
		return ""
	case len(allLevers):
		return IsolationStrict
	}
	names := make([]string, len(levers))
	for i, lever := range levers {
		names[i] = string(lever)
	}
	return customIsolationVersion + ":" + strings.Join(names, ",")
}

// claudeIsolation turns levers into the flag settings and denied tools of one
// Claude session. It returns no context when no setting is involved.
func claudeIsolation(levers []Lever) (*ClaudeContext, []string) {
	var (
		context *ClaudeContext
		denied  []string
	)
	touch := func() *ClaudeContext {
		if context == nil {
			context = &ClaudeContext{}
		}
		return context
	}
	for _, lever := range levers {
		switch lever {
		case LeverAutoMemory:
			off := false
			touch().AutoMemoryEnabled = &off
		case LeverConnectors:
			touch().DisableClaudeAiConnectors = true
		case LeverSkillListing:
			touch().SkillListingMaxDescChars = 120
			touch().SkillListingBudgetFraction = 0.0001
		case LeverSubagents:
			denied = append(denied, "Agent")
		case LeverHostTools:
			denied = append(denied, hostOnlyTools...)
		}
	}
	slices.Sort(denied)
	return context, denied
}

// LeverInfo describes one lever for the Owner: what the native harness does,
// what Antra changes, why, and what that costs.
type LeverInfo struct {
	ID         Lever  `json:"id"`
	Label      string `json:"label"`
	Native     string `json:"native"`
	Antra      string `json:"antra"`
	Mechanism  string `json:"mechanism"`
	Reason     string `json:"reason"`
	Impact     string `json:"impact"`
	Limitation string `json:"limitation"`
}

// LeverCatalog lists every lever in display order.
func LeverCatalog() []LeverInfo {
	return []LeverInfo{
		{
			ID: LeverAutoMemory, Label: "Auto-memory",
			Native:     "Claude reads and writes its own memory directory and lists it in every session.",
			Antra:      "The session neither reads nor writes auto-memory.",
			Mechanism:  "flag setting autoMemoryEnabled: false",
			Reason:     "Approved engineering knowledge replaces an unreviewed memory channel, and memory text is part of every first request.",
			Impact:     "Measured on one Mac: about 2,000 fewer input tokens on the first request. Notes the agent would have saved are not kept between sessions.",
			Limitation: "Your own Claude Code keeps its memory; only sessions Antra starts are affected.",
		},
		{
			ID: LeverConnectors, Label: "Account connectors",
			Native:     "claude.ai connectors (mail, calendar, documents) join the session with their tools and instructions.",
			Antra:      "The account's claude.ai connectors stay out of the session.",
			Mechanism:  "flag setting disableClaudeAiConnectors: true",
			Reason:     "Engineering sessions do not need the Owner's mail or calendar, and connector tools add deferred tool names and instructions.",
			Impact:     "Connector tools are unavailable to the agent. Measured together with 120-character skill descriptions: about 5,700 fewer first-request tokens. MCP servers you configured yourself are not affected.",
			Limitation: "Only connectors synced from the claude.ai account; it does not touch MCP servers in your own configuration.",
		},
		{
			ID: LeverSkillListing, Label: "Short skill listing",
			Native:     "Every skill is listed with its full description.",
			Antra:      "Skills stay listed and invocable; descriptions are cut to fit a small budget.",
			Mechanism:  "flag settings skillListingMaxDescChars: 120, skillListingBudgetFraction: 0.0001",
			Reason:     "The full listing was about 18.8 KB for 38 skills in the measured installation.",
			Impact:     "Measured on one Mac: about 1,000 further tokens beyond 120-character descriptions. The agent picks a skill from a shorter description, so one with a vague name may be found less often.",
			Limitation: "Not measured for execution quality yet; a skill can still be invoked by name.",
		},
		{
			ID: LeverSubagents, Label: "Native subagents",
			Native:     "The Agent tool lets the session start Claude subagents.",
			Antra:      "The Agent tool is denied; Antra owns orchestration through its own roles.",
			Mechanism:  "denied tool Agent",
			Reason:     "A subagent is a second, unreviewed agent outside the issue's roles, reviewers and budget evidence.",
			Impact:     "Measured on one Mac: about 2,600 fewer first-request tokens. No native delegation inside one turn; the harness offers WebFetch directly instead.",
			Limitation: "Only narrows the session; it does not stop other agents on your team.",
		},
		{
			ID: LeverHostTools, Label: "Host-only tools",
			Native:     "ScheduleWakeup, ListAgents and ReportFindings serve Claude Code's own host features.",
			Antra:      "These three tools are denied.",
			Mechanism:  "denied tools ListAgents, ReportFindings, ScheduleWakeup",
			Reason:     "Antra provides none of those host features, and their tool schemas were about 9.3 KB of the first request.",
			Impact:     "Measured on one Mac: about 3,200 fewer first-request tokens. No /loop wake-ups, no messaging of other local Claude sessions, no review panel from inside an Antra session.",
			Limitation: "Your own Claude Code keeps them.",
		},
	}
}

// FixedChange is something Antra always does to start a session. It is shown
// so the Owner sees every difference from a plain native launch; none of it
// is an option.
type FixedChange struct {
	Label  string `json:"label"`
	Detail string `json:"detail"`
	Reason string `json:"reason"`
	Scope  string `json:"scope"`
}

// FixedChanges lists what Antra adds to every launch of the harness,
// whatever the isolation choice.
func FixedChanges(kind Kind) []FixedChange {
	switch kind {
	case Claude:
		return []FixedChange{
			{"Antra MCP server", "--mcp-config adds Antra's collaboration server for this turn; your own servers still load.", "Agents read and report issue work through it.", "Working"},
			{"Pre-approved Antra tools", "--allowedTools lists only Antra's own collaboration tools.", "Antra's tools must not raise a permission card per call. Every other tool keeps its native permission.", "Working"},
			{"Sandbox for Implement and Review", "--settings enables the sandbox, auto-allows sandboxed Bash and refuses unsandboxed commands.", "Edits stay inside the issue's worktree. This is a restriction; it is never relaxed.", "Working"},
			{"Edit mode for Implement", "--permission-mode acceptEdits for the implementing agent only.", "File edits in the isolated worktree need no card; commands still follow the sandbox and permissions.", "Working"},
			{"Worktree and extra directories", "The turn starts in the issue's worktree with --add-dir for linked repositories.", "One isolated worktree per issue; the canonical checkout is not edited.", "Working"},
			{"Model, effort and budget", "--model, --effort and --max-budget-usd come from the agent and Settings.", "These are your team and budget choices.", "Working"},
			{"Session identity", "--session-id and --resume give each turn a stable native session.", "Resume and recovery.", "Working"},
			{"Read-only start in chat", "The ACP adapter starts in read-only mode; writes ask through a Permission card.", "Chat never edits without your answer.", "Chat"},
			{"Telemetry", "Claude's OpenTelemetry export is pointed at a loopback receiver with a per-session token when telemetry is on.", "Native usage and tool evidence.", "Working and Chat"},
		}
	case Codex:
		return []FixedChange{
			{"Antra MCP server", "-c mcp_servers.agentic_engineering.* points Codex at Antra's loopback server with a bearer token from the environment.", "Agents read and report issue work through it.", "Working"},
			{"Workspace-write sandbox", "--sandbox workspace-write for the turn.", "Edits stay inside the worktree. This is a restriction; it is never relaxed.", "Working"},
			{"Worktree and extra directories", "--cd the issue's worktree with --add-dir for linked repositories.", "One isolated worktree per issue.", "Working"},
			{"Model and effort", "--model and model_reasoning_effort come from the agent.", "These are your team choices.", "Working"},
			{"Read-only start in chat", "The ACP adapter starts in read-only mode; writes ask through a Permission card.", "Chat never edits without your answer.", "Chat"},
		}
	}
	return nil
}

// HarnessSettingsView is everything the Owner needs to see about one
// harness: the choice, what each lever does, what is fixed and the effective
// launch.
type HarnessSettingsView struct {
	Kind        Kind          `json:"kind"`
	Label       string        `json:"label"`
	Mode        IsolationMode `json:"mode"`
	Selectable  bool          `json:"selectable"`
	Levers      []LeverState  `json:"levers"`
	Fixed       []FixedChange `json:"fixed"`
	Effective   NativeLaunch  `json:"effective"`
	Fingerprint string        `json:"fingerprint"`
	// RequireExclusions is the Owner's policy for saved skill exclusions.
	RequireExclusions bool `json:"requireExclusions"`
	// InlineChatKnowledge is the Owner's policy for Direct Chat's mandatory knowledge.
	InlineChatKnowledge bool `json:"inlineChatKnowledge"`
	// Note explains a limit of the harness, such as having no levers.
	Note string `json:"note,omitempty"`
}

// LeverState is a lever with whether the effective launch applies it. Every
// lever takes effect only in a new native session: a session reads its
// settings once, when it starts, and a live session keeps the set it started
// under.
type LeverState struct {
	LeverInfo
	Applied bool `json:"applied"`
}

// DescribeHarness resolves the choice for the harness and describes it.
func DescribeHarness(kind Kind, settings LaunchSettings) (HarnessSettingsView, error) {
	choice := settings.Isolation
	if kind != Claude && kind != Codex {
		return HarnessSettingsView{}, errors.New("unknown harness")
	}
	config, err := ResolveLaunch(kind, false, LaunchPreferences{Isolation: choice, RequireExclusions: settings.RequireExclusions})
	if err != nil {
		return HarnessSettingsView{}, err
	}
	view := HarnessSettingsView{
		Kind: kind, Label: kind.Label(), Fixed: FixedChanges(kind),
		Effective: config.Native(), Fingerprint: config.Fingerprint(), Levers: []LeverState{}, RequireExclusions: settings.RequireExclusions, InlineChatKnowledge: settings.InlineChatKnowledge,
	}
	if kind == Codex {
		view.Mode = IsolationNativeDefaults
		view.Note = "Codex has no context settings Antra narrows: its tools, skills, plugins and MCP servers load as the native CLI loads them. Only the fixed changes below apply."
		return view, nil
	}
	view.Selectable = true
	view.Mode = choice.Mode
	if view.Mode == "" {
		view.Mode = IsolationOptimized
	}
	for _, info := range LeverCatalog() {
		view.Levers = append(view.Levers, LeverState{LeverInfo: info, Applied: slices.Contains(config.IsolationLevers, info.ID)})
	}
	return view, nil
}
