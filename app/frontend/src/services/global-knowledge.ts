import type { AppState } from "../types";
import { nativeRuntime } from "./issue-runtime";

type Kind = "DOCUMENT" | "DRAFT";
type Bridge = {go?: {cmd?: {IssueRuntime?: {
  WorkingGlobalKnowledge(kind: Kind, records: Record<string, string>, importing: boolean): Promise<Record<string, string>>;
  DeleteWorkingGlobalKnowledge(kind: Kind, name: string): Promise<Record<string, string>>;
}}}};

export async function syncGlobalKnowledge(state: AppState, kind: Kind, importing = false, records: Record<string, string> = {}): Promise<void> {
  if (!nativeRuntime()) return;
  const runtime = (window as unknown as Bridge).go?.cmd?.IssueRuntime;
  if (!runtime?.WorkingGlobalKnowledge) throw new Error("Native global knowledge storage is unavailable.");
  const previous = kind === "DOCUMENT" ? state.knowledge : state.knowledgeDrafts ?? {};
  const saved = await runtime.WorkingGlobalKnowledge(kind, importing ? previous : records, importing);
  if (kind === "DOCUMENT") state.knowledge = saved;
  else state.knowledgeDrafts = saved;
}

export async function deleteGlobalDocument(state: AppState, name: string): Promise<void> {
  const runtime = (window as unknown as Bridge).go?.cmd?.IssueRuntime;
  if (!runtime?.DeleteWorkingGlobalKnowledge) throw new Error("Native global knowledge storage is unavailable.");
  state.knowledge = await runtime.DeleteWorkingGlobalKnowledge("DOCUMENT", name);
}
