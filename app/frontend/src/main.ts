import { syncDesktopSettings } from "./services/desktop-settings";
import { syncGlobalKnowledge } from "./services/global-knowledge";
import { syncRoles } from "./services/roles";
import { demoStore, hasSavedState } from "./services/demo-store";
import { createNavigation, createViewContext } from "./view-context";
import { mountController } from "./controller";
import { loadBoard } from "./services/work-board";
import { loadTeam } from "./services/team-registry";
import { restoreKnowledgeSource } from "./services/knowledge-source";
const root = document.querySelector<HTMLElement>("#root");
if (!root) throw new Error("Missing application root");
import { syncWorkingProjects } from "./services/working-projects";
const state = demoStore.load();
async function openTeam() {
  for (let attempt = 0; ; attempt++) {
    try {
      const importing = hasSavedState();
      await syncDesktopSettings(state, importing);
      await syncRoles(state, importing);
      await syncGlobalKnowledge(state, "DOCUMENT", importing);
      await syncGlobalKnowledge(state, "DRAFT", importing);
      await loadTeam(state, importing);
      const knowledgeRoot = Object.values(state.agentProfiles ?? {}).map(profile => profile.knowledgeRoot).find(Boolean);
      try { state.knowledgePack = await restoreKnowledgeSource(hasSavedState() ? state.knowledgePack : undefined, knowledgeRoot); }
      catch (error) {
        if (String(error).includes("desktop is not ready")) throw error;
        console.error("Load persisted knowledge source", error);
        state.knowledgePack = undefined;
        window.alert("Could not restore the selected knowledge source. " + String(error));
      }
      await syncWorkingProjects(state, {migrate: hasSavedState()});
      await loadBoard(true);
      return;
    } catch (error) {
      if (attempt >= 40 || !String(error).includes("desktop is not ready")) throw error;
      await new Promise(resolve => setTimeout(resolve, 125));
    }
  }
}
void openTeam().then(
  () => mountController(root, createViewContext(state, createNavigation())),
  error => {
    root.textContent = "Could not open the Team registry. " + String(error);
  },
);
