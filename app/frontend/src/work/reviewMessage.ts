export type ParsedReview = { verdict: string; findings: string; verification: string };
const shape = /^Review verdict:\s*(\S+)\s*\n\s*\nFindings:\n([\s\S]*?)\n\s*\nVerification:\n([\s\S]*)$/;
export function parseReviewMessage(body: string): ParsedReview | undefined {
 const match = shape.exec(body.trim());
 return match ? { verdict: match[1], findings: match[2].trim(), verification: match[3] } : undefined;
}

export const verdictLabel = (verdict: string): string =>
  verdict.toUpperCase() === "APPROVED" ? "Approved" : verdict.toUpperCase() === "CHANGES_REQUESTED" ? "Changes requested" : verdict;

export const stateKey = (state: string): string => state.toLowerCase();
