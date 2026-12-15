const unassigned = "Unassigned";

export function agentSlot(value: string): string {
  const trimmed = value.trim();
  return trimmed === unassigned ? "" : trimmed;
}

export function reviewerIsAssignee(assignee: string, reviewer: string): boolean {
  const slot = agentSlot(assignee);
  return slot !== "" && slot === agentSlot(reviewer);
}
