import { createIssue } from "./natissue.mjs";
export default async (ctx) => {
  await ctx.waitFor("document.body.innerText.length>50"); await ctx.sleep(2500);
  await createIssue(ctx, {
    title: "M1-AT-01 — Implement end-to-end service health monitoring",
    description: "Implement service health monitoring across both repositories.\n\nBackend: provide GET /health returning HTTP 200 with {\"status\":\"ok\"}.\nFrontend: show a healthy state and an unavailable state, with appropriate error handling.\nAdd automated tests in both repositories and follow the applicable engineering standards.",
    criteria: "AC-01: Backend endpoint GET /health returns HTTP 200 with exactly {\"status\":\"ok\"}.\nAC-02: Frontend healthy state works.\nAC-03: Frontend unavailable state works.\nAC-04: Backend tests pass (go test ./...).\nAC-05: Frontend tests and build pass (npm test and npm run build).\nAC-06: An independent Reviewer confirms the implementation.\nAC-07: Code delivery has evidence for both repositories.",
    assignee: "Claude Developer · Developer", reviewer: "Codex Reviewer · Reviewer",
  });
  await ctx.screenshot(process.env.DIR + "/n01-created.png");
};
