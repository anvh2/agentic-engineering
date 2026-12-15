import {DeleteKnowledge, ListKnowledge, SaveKnowledge} from "../wailsjs/go/cmd/IssueRuntime";
import type {models} from "../wailsjs/go/models";
import type { AppState } from "../types";
import { nativeRuntime } from "./issue-runtime";

type Kind = "DOCUMENT" | "DRAFT";
const statusOf = (kind: Kind) => kind === "DOCUMENT" ? "PUBLISHED" : "DRAFT";
const documents = (rows: models.Knowledge[]): Record<string,string> => Object.fromEntries((rows ?? []).map(row => [row.name, row.content]));

function store(state: AppState, kind: Kind, saved: Record<string,string>) {
  if (kind === "DOCUMENT") state.knowledge = saved;
  else state.knowledgeDrafts = saved;
}

export async function syncGlobalKnowledge(state: AppState, kind: Kind, records: Record<string, string> = {}): Promise<void> {
  if (!nativeRuntime()) return;
  const rows = Object.keys(records).length ? await SaveKnowledge(statusOf(kind), records) : await ListKnowledge(statusOf(kind));
  store(state, kind, documents(rows));
}

export async function deleteGlobalDocument(state: AppState, name: string): Promise<void> {
  if (!nativeRuntime()) return;
  store(state, "DOCUMENT", documents(await DeleteKnowledge(statusOf("DOCUMENT"), name)));
}
