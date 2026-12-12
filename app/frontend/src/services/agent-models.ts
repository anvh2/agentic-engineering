import type { Agent } from "../types";
import { ListAgentModels } from "../wailsjs/go/cmd/AgentConnection";
import type { configuration } from "../wailsjs/go/models";
import { configuredPath } from "./agent-connection";
import { nativeRuntime } from "./issue-runtime";

/** The models a harness's own CLI offers, the same list its /model command shows. */
export interface ModelCatalog { state: "ready" | "error"; options: configuration.ModelOption[]; error: string }

const catalogs: Partial<Record<Agent, ModelCatalog>> = {};
const pending: Partial<Record<Agent, Promise<void>>> = {};

/** undefined while the first request is still running. */
export const modelCatalog = (harness: Agent): ModelCatalog | undefined => catalogs[harness];

/** Asks the native CLI once; force asks again, for example after signing in. */
export function loadModels(harness: Agent, force = false): Promise<void> {
  if (!force && catalogs[harness]) return Promise.resolve();
  if (!nativeRuntime()) {
    catalogs[harness] = { state: "error", options: [], error: "Open the native desktop app to list models." };
    return Promise.resolve();
  }
  pending[harness] ??= ListAgentModels(harness, configuredPath(harness))
    .then(options => { catalogs[harness] = { state: "ready", options: options ?? [], error: "" }; })
    .catch(error => { catalogs[harness] = { state: "error", options: [], error: String(error) }; })
    .finally(() => { delete pending[harness]; });
  return pending[harness]!;
}

/** Forgets the cached list so the next request reads the CLI again. */
export function forgetModels(harness: Agent): void { delete catalogs[harness]; }

// Reasoning effort mirrors the runtime rules (service/team/model/effort.go): empty is
// the native default; Claude Code 2.1.59 documents low, medium and high; Codex
// accepts an effort its model advertises, so only its identifier shape is checked.
export const claudeEfforts = ["low", "medium", "high"] as const;
export function effortError(harness: Agent, effort: string): string {
  if (!effort) return "";
  if (harness === "Claude") return (claudeEfforts as readonly string[]).includes(effort) ? "" : "Claude accepts low, medium or high reasoning effort; leave it empty for the native default.";
  return /^[a-z][a-z0-9_-]{0,31}$/.test(effort) ? "" : "Codex reasoning effort must be a lowercase value its model advertises, such as low, medium, high or xhigh; leave it empty for the native default.";
}
