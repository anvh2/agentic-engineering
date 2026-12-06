import { syncDesktopSettings } from "./services/desktop-settings";
import { syncGlobalKnowledge } from "./services/global-knowledge";
import { syncRoles } from "./services/roles";
import { emptyState, readLegacyState } from "./services/legacy-state";
import { nativeRuntime } from "./services/issue-runtime";
import { loadHarnessPaths } from "./services/agent-connection";
import { readSelectedProject } from "./services/chat-history";
import { createNavigation, createViewContext } from "./view-context";
import { mountController } from "./controller";
import { loadBoard } from "./services/work-board";
import { loadTeam } from "./services/team-registry";
import { restoreKnowledgeSource } from "./services/knowledge-source";
import { AcceptsBrowserImport } from "./wailsjs/go/cmd/IssueRuntime";
const root = document.querySelector<HTMLElement>("#root");
if (!root) throw new Error("Missing application root");
import { syncWorkingProjects } from "./services/working-projects";
// Browser records of earlier builds only feed the first SQLite import of the
// default data directory; a browser preview or an explicit data directory
// starts empty. The browser storage is read, never cleared.
const state = emptyState();
const navigation = createNavigation();
async function openTeam() {
  const legacy = nativeRuntime() && await AcceptsBrowserImport() ? readLegacyState() : undefined;
  if (legacy) Object.assign(state, legacy);
  const importing = legacy !== undefined;
  for (let attempt = 0; ; attempt++) {
    try {
      await loadHarnessPaths(importing);
      await syncDesktopSettings(state, importing);
      await syncRoles(state, importing);
      await syncGlobalKnowledge(state, "DOCUMENT", importing);
      await syncGlobalKnowledge(state, "DRAFT", importing);
      await loadTeam(state, importing);
      const knowledgeRoot = Object.values(state.agentProfiles ?? {}).map(profile => profile.knowledgeRoot).find(Boolean);
      try { state.knowledgePack = await restoreKnowledgeSource(legacy?.knowledgePack, knowledgeRoot); }
      catch (error) {
        if (String(error).includes("desktop is not ready")) throw error;
        console.error("Load persisted knowledge source", error);
        state.knowledgePack = undefined;
        window.alert("Could not restore the selected knowledge source. " + String(error));
      }
      await syncWorkingProjects(state, {migrate: importing});
      await loadBoard(importing);
      const selected = await readSelectedProject();
      if (selected === "all" || state.projects.some(project => project.id === selected)) navigation.projectFilter = selected;
      return;
    } catch (error) {
      if (attempt >= 40 || !String(error).includes("desktop is not ready")) throw error;
      await new Promise(resolve => setTimeout(resolve, 125));
    }
  }
}
void openTeam().then(
  () => mountController(root, createViewContext(state, navigation)),
  error => {
    root.textContent = "Could not open the Team registry. " + String(error);
  },
);
