// Verification stays free text, including reviews stored by older versions.
export type ParsedReview = { verdict: string; findings: string; verification: string };
const shape = /^Review verdict:\s*(\S+)\s*\n\s*\nFindings:\n([\s\S]*?)\n\s*\nVerification:\n([\s\S]*)$/;
export function parseReviewMessage(body: string): ParsedReview | undefined {
 const match = shape.exec(body.trim());
 return match ? { verdict: match[1], findings: match[2].trim(), verification: match[3] } : undefined;
}

// Verdict values are stored in a canonical upper-case form but older records
// and agents write them in lower case; both read the same way.
export const verdictLabel = (verdict: string): string =>
  verdict.toUpperCase() === "APPROVED" ? "Approved" : verdict.toUpperCase() === "CHANGES_REQUESTED" ? "Changes requested" : verdict;

// Run, verdict and task states reach the UI in UPPER_SNAKE_CASE (DB-20). The UI
// translates them to labels here; styles key off the lower-case form.
export const stateKey = (state: string): string => state.toLowerCase();
