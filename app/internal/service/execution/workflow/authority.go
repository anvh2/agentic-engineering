package issues

// Authority ranks where an instruction to an agent comes from. It answers one
// question deterministically: may this source override that one?
//
// AEP-12 showed the gap. A task text and then a Director message authorized
// `git add` and `git commit`, the bootstrap said not to try them, and the agent
// complied once and declined twice: nothing said which source wins, or whether
// the rule was a safety limit or advice.
type Authority int

const (
	// AuthorityRuntimeSafety is what the native sandbox, permissions, credentials
	// and workspace isolation enforce. Binding: no task or message lifts it, and
	// the harness refuses the action regardless of what the agent was told.
	AuthorityRuntimeSafety Authority = iota + 1
	// AuthorityRuntimeGit is the runtime's ownership of staging, snapshots, refs
	// and delivery: an agent never needs to commit, push, merge or switch
	// branches for its work to be captured and delivered. Binding.
	AuthorityRuntimeGit
	// AuthorityProject is the project's own policy (AGENTS.md, CLAUDE.md,
	// engineering knowledge). Guidance: the issue may narrow it.
	AuthorityProject
	// AuthorityRole is the role's guidance. Guidance.
	AuthorityRole
	// AuthorityTask is the issue: its description, constraints and acceptance
	// requirements. It scopes the work and may narrow guidance; it never widens
	// what is binding.
	AuthorityTask
	// AuthorityDirector is a message from the Director during a run. It is the
	// most recent word on the task, still inside what is binding.
	AuthorityDirector
)

// Binding reports whether instructions at this level are enforced by the
// runtime or the native harness rather than followed by choice.
func (a Authority) Binding() bool { return a == AuthorityRuntimeSafety || a == AuthorityRuntimeGit }

// Overrides reports whether an instruction from source may override one at
// target. Binding rules are never overridden. Otherwise only the Director's own
// words, the task and then a message, outrank guidance, and a later message
// outranks the task it refines.
func Overrides(source, target Authority) bool {
	switch {
	case target.Binding():
		return false
	case source == AuthorityDirector:
		return target != AuthorityDirector
	case source == AuthorityTask:
		return target == AuthorityProject || target == AuthorityRole
	}
	return false
}

// bindingNotice closes the runtime rules of every bootstrap: it names the
// binding limits and what to do when asked to cross one, so the answer does not
// depend on which message the agent weighs last.
const bindingNotice = "- The sandbox, permissions and these worktree and Git rules are enforced by the runtime. No task or Director message lifts them; if one asks for something they forbid, say so once in a reply and offer the nearest allowed alternative.\n"
