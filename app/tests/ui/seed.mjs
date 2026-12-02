// Seeds a team, a two-repository project and a Health Service issue through the Wails bridge.
export default async ({ evaluate, sleep }) => {
  for (let i = 0; i < 60; i++) { if (await evaluate("!!window.go?.cmd?.IssueRuntime")) break; await sleep(500); }
  const R = process.env.REPOS, K = process.env.KNOWLEDGE;
  const uid = (n) => `00000000-0000-4000-8000-0000000000${n}`;
  const js = (v) => JSON.stringify(v);
  const call = (expr) => evaluate(`(async()=>{try{return {ok:await ${expr}}}catch(e){return {err:String(e)}}})()`);
  console.log("source", js(await call(`window.go.cmd.IssueRuntime.WorkingKnowledgeSource({root:${js(K)},repository:"",ref:"local",manifest:"manifest.json"},false)`)));
  const prof = (n, name, username, role, harness) => ({ id: uid(n), name, username, role, harness, model: "Default", knowledgeRoot: K, languages: ["go"], assigned: [], assignedGroups: [] });
  console.log("team", js(await call(`window.go.cmd.IssueRuntime.SaveTeamAgents(${js([prof(11, "Alex", "alex", "Lead", "Claude"), prof(12, "Andrew", "andrew", "Developer", "Claude"), prof(13, "Taylor", "taylor", "Reviewer", "Codex")])})`)));
  const project = { id: "project-m1", name: "M1 Acceptance", description: "Health service", issuePrefix: "HLTH", profile: {}, sources: {}, tools: {}, environments: [],
    repositories: [{ id: "repo-backend", name: "m1-test-backend", path: R + "/backend" }, { id: "repo-frontend", name: "m1-test-frontend", path: R + "/frontend" }], defaultRepository: "repo-backend", knowledge: {} };
  console.log("project", js(await call(`window.go.cmd.IssueRuntime.WorkingProjects(${js([project])},false).then(p=>p.length)`)));
  await call(`window.go.cmd.IssueRuntime.SelectedProject("project-m1",true)`);
  await evaluate("location.reload()");
  const criteria = "Backend GET /health returns 200 with {\"status\":\"ok\"}.\nFrontend shows the healthy state.\nFrontend shows the unavailable state.\nBackend tests pass.\nFrontend tests pass.";
  const issues = [];
  for (const [i, title] of ["Implement end-to-end service health monitoring", "Implement end-to-end service health monitoring [defect]"].entries()) {
    issues.push({ id: `10000000-0000-4000-8000-00000000000${i + 1}`, issueKey: "HLTH", project: "project-m1", title, description: "Backend and frontend health monitoring.", criteria, assignee: uid(12), reviewer: uid(13), repository: "repo-backend", priority: "HIGH", status: "TODO", createdAt: new Date().toISOString(), revision: 0, workspacePolicy: "ISOLATED", commitPolicy: "NO_COMMITS", comments: [] });
  }
  for (const issue of issues) console.log("issue", issue.issueKey, js(await call(`window.go.cmd.IssueRuntime.SaveWorkingIssue(${js(issue)}).then(i=>i.status)`)));
};
