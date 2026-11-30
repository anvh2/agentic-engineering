import type { AppState } from "../types";
import { starter } from "./fixtures";

// Retain the historical browser snapshot solely as one-time import evidence.
// The desktop database is authoritative for Projects, Team and Working.
const key = "agentic-v2-app-demo";
const uiKey = "agentic-v2-ui-preferences";
export const hasSavedState = () => localStorage.getItem(key) !== null;

export interface DemoStore { load(): AppState; save(state: AppState): void }

function desktopReady(): boolean {
  return Boolean((window as unknown as {go?: {cmd?: {IssueRuntime?: unknown}}}).go?.cmd?.IssueRuntime);
}

export const demoStore: DemoStore = {
  load() {
    let historical: AppState | undefined;
    try {
      const value = JSON.parse(localStorage.getItem(key) || "null");
      if (value && ["projects", "repos", "objectives", "sessions", "messages", "decisions"].every(k => Array.isArray(value[k])) && value.roles && value.knowledge && value.settings) {
        for (const project of value.projects) project.knowledge ??= {};
        historical = value as AppState;
      }
    } catch { /* fall back to fixtures */ }

    const state = historical ?? structuredClone(starter);
    if (!desktopReady()) return state;
    // The fixture projects and native usage estimates are never production data.
    if (!historical) {
      state.projects = [];
      state.repos = [];
      state.roles = {};
      state.knowledge = {};
      state.objectives = [];
      state.sessions = [];
      state.messages = [];
      state.decisions = [];
      state.settings = { budget: 0, approval: false };
    }

    // Existing browser records must remain available for the first SQLite import.
    // Once imported, the backend replaces these in-memory collections at startup.
    try {
      const preferences = JSON.parse(localStorage.getItem(uiKey) || "null");
      if (preferences && typeof preferences === "object") {
        if (typeof preferences.approval === "boolean") state.settings.approval = preferences.approval;
        if (typeof preferences.budget === "number" && Number.isFinite(preferences.budget)) state.settings.budget = preferences.budget;
      }
    } catch { /* use defaults */ }
    return state;
  },
  save(state) {
    if (!desktopReady()) {
      localStorage.setItem(key, JSON.stringify(state));
      return;
    }
    // Never rewrite legacy business data: migration input remains immutable
    // and all subsequent business changes use the SQLite-backed commands.
    // The old preferences key is retained only as migration evidence.
  }
};
