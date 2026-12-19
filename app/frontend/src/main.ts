import type { AppState } from "./types";
import { syncDesktopSettings } from "./services/desktop-settings";
import { syncGlobalKnowledge } from "./services/global-knowledge";
import { syncRoles } from "./services/roles";
import { nativeRuntime } from "./services/issue-runtime";
import { loadHarnessPaths } from "./services/agent-connection";
import { readSelectedProject } from "./services/chat-history";
import { createNavigation, createViewContext } from "./view-context";
import { mountController } from "./controller";
import { loadBoard } from "./services/work-board";
import { loadTeam } from "./services/team-registry";
import { restoreKnowledgeSource } from "./services/knowledge-source";
import { describeStartupFailure, openWithin, renderStartup } from "./bootstrap";
const root = document.querySelector<HTMLElement>("#root");
if (!root) throw new Error("Missing application root");
import { syncWorkingProjects } from "./services/working-projects";
import { notify } from "./services/dialogs";
const state: AppState = { projects: [], repos: [], roles: {}, knowledge: {}, settings: { budgetCents: 0 } };
const navigation = createNavigation();
async function openTeam() {
  await loadHarnessPaths();
  await syncDesktopSettings(state);
  await syncRoles(state);
  await syncGlobalKnowledge(state, "DOCUMENT");
  await syncGlobalKnowledge(state, "DRAFT");
  await loadTeam(state);
  const knowledgeRoot = Object.values(state.agentProfiles ?? {}).map(profile => profile.knowledgeRoot).find(Boolean);
  try { state.knowledgePack = await restoreKnowledgeSource(knowledgeRoot); }
  catch (error) {
    if (String(error).includes("desktop is not ready")) throw error;
    console.error("Load persisted knowledge source", error);
    state.knowledgePack = undefined;
    notify("Could not restore the selected knowledge source. " + String(error));
  }
  await syncWorkingProjects(state, {});
  await loadBoard();
  const selected = await readSelectedProject();
  if (selected === "all" || state.projects.some(project => project.id === selected)) navigation.projectFilter = selected;
}
async function start() {
  renderStartup(root!, { phase: "starting" });
  try {
    await openWithin(openTeam);
    mountController(root!, createViewContext(state, navigation));
  } catch (error) {
    console.error("Open the Team registry", error);
    renderStartup(root!, { phase: "failed", message: describeStartupFailure(error), retry: () => void start() });
  }
}
void start();
