// A reviewer's verdict reaches the Developer as one message: the verdict, the
// findings and a JSON list of criterion results. This turns that text into
// structured data so the Collaboration tab can show readable evidence instead of
// raw JSON. Anything that does not parse is shown unchanged.
export type CriterionEvidence = { id: string; status: string; evidence: string; command?: string };
export type ParsedReview = { verdict: string; findings: string; criteria: CriterionEvidence[] };

const shape = /^Review verdict:\s*(\S+)\s*\n\s*\nFindings:\n([\s\S]*?)\n\s*\nVerification:\n([\s\S]*)$/;

export function parseReviewMessage(body: string): ParsedReview | undefined {
  const match = shape.exec(body.trim());
  if (!match) return undefined;
  let raw: unknown;
  try {
    raw = JSON.parse(match[3]);
  } catch {
    return undefined;
  }
  if (!Array.isArray(raw)) return undefined;
  const criteria: CriterionEvidence[] = [];
  for (const entry of raw) {
    if (typeof entry !== "object" || entry === null) return undefined;
    const e = entry as Record<string, unknown>;
    if (typeof e.id !== "string" || typeof e.status !== "string") return undefined;
    criteria.push({
      id: e.id,
      status: e.status,
      evidence: typeof e.evidence === "string" ? e.evidence : "",
      command: typeof e.command === "string" && e.command !== "" ? e.command : undefined,
    });
  }
  return { verdict: match[1], findings: match[2].trim(), criteria };
}

// Verdict values are stored in a canonical upper-case form but older records
// and agents write them in lower case; both read the same way.
export const verdictLabel = (verdict: string): string =>
  verdict.toUpperCase() === "APPROVED" ? "Approved" : verdict.toUpperCase() === "CHANGES_REQUESTED" ? "Changes requested" : verdict;

// Run, verdict and task states reach the UI in UPPER_SNAKE_CASE (DB-20). The UI
// translates them to labels here; styles key off the lower-case form.
export const stateKey = (state: string): string => state.toLowerCase();

// The pill style of a criterion result, shared by every view of the evidence.
export const outcomeTone = (status: string): string =>
  ["PASSED", "NOT_APPLICABLE"].includes(status.toUpperCase()) ? "Accepted" : status.toUpperCase() === "FAILED" ? "Failed" : "Running";
