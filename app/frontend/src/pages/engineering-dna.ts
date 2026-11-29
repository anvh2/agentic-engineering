import type { ViewContext } from "../view-context";
import { renderKnowledge } from "./knowledge-workspace";
export function renderEngineeringDNA(ctx:ViewContext):string { return renderKnowledge(ctx); }
