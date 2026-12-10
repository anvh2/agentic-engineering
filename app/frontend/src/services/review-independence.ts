// "Unassigned" is the sentinel the issue form and the store use for "no agent".
// Two empty slots are not one agent in both roles.
const unassigned = "Unassigned";

export function agentSlot(value: string): string {
  const trimmed = value.trim();
  return trimmed === unassigned ? "" : trimmed;
}

// reviewerIsAssignee reports whether one real agent was picked as assignee and reviewer.
export function reviewerIsAssignee(assignee: string, reviewer: string): boolean {
  const slot = agentSlot(assignee);
  return slot !== "" && slot === agentSlot(reviewer);
}
