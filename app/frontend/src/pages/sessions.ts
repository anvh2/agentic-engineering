import {renderRunTimeline} from "./issue-insights";
import type { ViewContext } from "../view-context";
import { allExecutions } from "../services/issue-runtime";
import { heading, emptyState, action } from "../components/primitives";
export function renderSessions(_ctx: ViewContext): string {
  if (!allExecutions().some(run => (run.runs ?? []).length)) return emptyState("No executions yet", "Execution history, agent runs and review evidence will appear after your first issue runs.", action("Go to Working", 'data-page="Objectives"', true), "terminal");
  return heading("Executions","Native runs from Working issues")+renderRunTimeline();
}
