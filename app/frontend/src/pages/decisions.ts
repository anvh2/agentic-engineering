import type { ViewContext } from "../view-context";
import { heading } from "../components/primitives";
export function renderDecisions(ctx: ViewContext): string {
  return heading("Decisions","Technical trade-offs and audit trail")+ctx.decisionList();
}
