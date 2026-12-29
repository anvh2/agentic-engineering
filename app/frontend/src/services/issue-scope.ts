// An issue's repository scope as the issue editor keeps it: a list of
// repository view ids, where an empty list means every linked repository.

export function scopeIds(value: string): string[] {
  return [...new Set(value.split(",").map(id => id.trim()).filter(Boolean))];
}

// toggleRepository returns the scope after turning one repository on or off.
// Choosing every linked repository is the same as choosing none, so it
// returns an empty list; turning off the last chosen repository is refused
// and returns the scope unchanged.
export function toggleRepository(chosen: readonly string[], id: string, on: boolean, linked: readonly string[]): string[] {
  const effective = chosen.length ? chosen.filter(x => linked.includes(x)) : [...linked];
  const next = on ? [...new Set([...effective, id])] : effective.filter(x => x !== id);
  if (next.length === 0) return [...chosen];
  if (linked.every(x => next.includes(x))) return [];
  return linked.filter(x => next.includes(x));
}

export function scopeSummary(chosen: readonly string[], names: ReadonlyMap<string, string>): string {
  if (chosen.length === 0) return "All linked repositories";
  return chosen.map(id => names.get(id) ?? "Unlinked repository").join(", ");
}
