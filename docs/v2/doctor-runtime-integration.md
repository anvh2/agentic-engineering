# Doctor and runtime integration

PR #152 owns discovery and explicit role preferences. PR #153 owns effective launch configuration and session compatibility. Integrate after the corrected M1 contract is available; do not introduce another launcher or resolver.

## Claude first

- Resolve the assigned role from the authoritative team registry for Chat and Working.
- Read persisted role exclusions from SQLite. Missing preferences mean inherit.
- Pass normalized exclusions into the shared M1 effective configuration resolver.
- Preserve native defaults, authentication, permissions, sandbox, MCP and telemetry.
- Verify installed Claude CLI support for skillOverrides, including the off value and settings precedence, before enforcing exclusions. The existing preview is a candidate, not proof of support.
- Use the provider's per-launch settings mechanism. Never rewrite global or project settings.
- Include effective overrides in session compatibility; do not resume an incompatible session.
- Reject unsupported explicit overrides with actionable diagnostics rather than silently ignoring them.
- Use the same resolver for UI preview and execution. Distinguish requested from effective state.

## Acceptance

Offline fixtures must cover empty preferences, explicit exclusions, different roles, changed preferences, unsupported CLI versions, and Chat/Working parity. Verify global settings remain unchanged. Use a local fake endpoint to inspect effective launch behavior without paid inference where supported. Native acceptance requires separate owner authorization. Do not claim enforcement from JSON preview alone.

Codex remains a separate provider integration using the same contract.
