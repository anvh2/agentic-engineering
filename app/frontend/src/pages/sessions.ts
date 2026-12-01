import {renderRunTimeline} from "./issue-insights";
import type { ViewContext } from "../view-context";
import { heading } from "../components/primitives";
export function renderSessions(_ctx: ViewContext): string {
  return heading("Executions","Native runs from Working issues")+renderRunTimeline();
}
