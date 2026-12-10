// Drives the owner's own running application, built with -tags agentmock and
// pointed at the owner's data directory, through the Wails bridge and the UI.
// It only adds a project, repositories-by-path and issues, and starts them
// through the board. It never edits a database, deletes anything or starts a
// native CLI. Run: REPOS=<dir with backend and frontend> DIR=<shots> \
//   node cdp.mjs http://localhost:34115 owner-acceptance.mjs
import { drag } from "./lib.mjs";
import { writeFileSync } from "node:fs";

const PROJECT = process.env.PROJECT_ID || "m1-mock-acceptance";
const PROJECT_NAME = process.env.PROJECT_NAME || "M1 Acceptance (AgentMock)";
const PREFIX = process.env.ISSUE_PREFIX || "M1A";
const REPO = PREFIX.toLowerCase();
const results = [];
const check = (id, name, ok, detail = "") => { results.push({ id, name, ok: !!ok, detail }); console.log(`${ok ? "PASS" : "FAIL"} ${id} ${name}${detail ? " — " + detail : ""}`); };

export default async ({ evaluate, screenshot, sleep, errors, click, text, waitFor }) => {
  const dir = process.env.DIR, R = process.env.REPOS;
  const shot = (name) => screenshot(`${dir}/${name}.png`);
  const bridge = (expr) => evaluate(`(async()=>{try{return await ${expr}}catch(e){return {error:String(e)}}})()`);
  const js = JSON.stringify;
  await waitFor("!!window.go?.cmd?.IssueRuntime");
  const previous = await bridge(`window.go.cmd.IssueRuntime.SelectedProject("",false)`);
  console.log("selected project before the run", js(previous), "(restored to", process.env.OWNER_PROJECT || "p1", "at the end)");

  const agents = await bridge(`window.go.cmd.IssueRuntime.ListTeamAgents()`);
  const developer = agents.find((a) => a.role === "Developer" && a.username === "andrew") || agents.find((a) => a.role === "Developer");
  const reviewer = agents.find((a) => a.role === "Reviewer");
  check("OWN-01", "the owner's Developer and Reviewer profiles exist", developer && reviewer, `${developer?.username}/${developer?.harness} -> ${reviewer?.username}/${reviewer?.harness}`);

  const project = { id: PROJECT, name: PROJECT_NAME, description: "Scripted-agent acceptance. No native inference.", issuePrefix: PREFIX, profile: {}, sources: {}, tools: {}, environments: [],
    repositories: [{ id: REPO + "-backend", name: REPO + "-backend", path: R + "/backend" }, { id: REPO + "-frontend", name: REPO + "-frontend", path: R + "/frontend" }], defaultRepository: REPO + "-backend", knowledge: {} };
  const saved = await bridge(`window.go.cmd.IssueRuntime.WorkingProjects(${js([project])},false).then(p=>p.map(x=>x.id))`);
  check("OWN-02", "the acceptance project is added without touching other projects", saved.includes(PROJECT) && saved.length >= 2, js(saved));
  await bridge(`window.go.cmd.IssueRuntime.SelectedProject(${js(PROJECT)},true)`);
  await evaluate("location.reload()"); await sleep(3500); await waitFor("document.body.innerText.length>50");
  await click("Work"); await sleep(1000);

  const criteria = "Backend GET /health returns 200 with {\"status\":\"ok\"}.\nFrontend shows the healthy state.\nFrontend shows the unavailable state.\nBackend tests pass.\nFrontend tests pass.";
  const titles = [
    "[M1 Acceptance] Execution Lifecycle — health service",
    "[M1 Acceptance] Review and Revision — health service [defect]",
    "[M1 Acceptance] Context Efficiency — health service",
    "[M1 Acceptance] Execution Tracer — health service",
    "[M1 Acceptance] Attempt Comparison — health service",
  ];
  const issues = [];
  for (const [i, title] of titles.entries()) {
    const id = await evaluate("crypto.randomUUID()");
    const saved = await bridge(`window.go.cmd.IssueRuntime.SaveWorkingIssue(${js({ id, issueKey: PREFIX, project: PROJECT, title, description: "Backend and frontend health monitoring.", criteria, assignee: developer.id, reviewer: reviewer.id, repository: REPO + "-backend", priority: "HIGH", status: "TODO", createdAt: new Date().toISOString(), revision: 0, workspacePolicy: "ISOLATED", commitPolicy: "NO_COMMITS", comments: [] })})`);
    issues.push({ id: saved.id || id, title, key: saved.issueKey, saved });
    console.log("issue", saved.issueKey, saved.id, saved.status, saved.error || "");
  }
  check("OWN-03", "five [M1 Acceptance] issues exist through the application API", issues.every((x) => x.saved.id), issues.map((x) => x.key).join(","));
  await evaluate("location.reload()"); await sleep(3500); await waitFor("document.body.innerText.length>50");
  await click("Work"); await sleep(1000); await shot("owner-01-board-todo");

  const phase = (id) => bridge(`window.go.cmd.IssueRuntime.GetIssueExecution(${js(id)})`);
  // Start issues 1-4 through the board (drag Todo -> In Progress).
  for (const issue of issues.slice(0, 4)) {
    const ok = await drag(evaluate, issue.id, "In Progress");
    check("OWN-04", `drag ${issue.key} to In Progress starts it`, ok); await sleep(1500);
  }
  await shot("owner-02-running");
  // Attempt comparison: start, stop mid-run, then fresh start for a second attempt.
  const fifth = issues[4];
  await drag(evaluate, fifth.id, "In Progress");
  let running = false;
  for (let i = 0; i < 60 && !running; i++) { const e = await phase(fifth.id); running = e && /IMPLEMENT|RUNNING|PREPARING/i.test(e.phase || ""); if (!running) await sleep(500); }
  const stopped = await bridge(`window.go.cmd.IssueRuntime.StopIssue(${js(fifth.id)})`);
  check("OWN-05", "the fifth execution is stopped mid-run", stopped && !stopped.error, js({ phase: stopped?.phase, err: stopped?.error }));

  // Wait until issues 1-4 reach review.
  const settle = async (id, ms = 240000) => { const end = Date.now() + ms; let e; while (Date.now() < end) { e = await phase(id); if (e && /IN_REVIEW|AWAITING_REVIEW|ACCEPTED|FAILED|STOPPED|INTERRUPTED/.test(e.phase || "")) break; await sleep(1000); } return e; };
  const finals = [];
  for (const issue of issues.slice(0, 4)) finals.push(await settle(issue.id));
  for (const [i, e] of finals.entries()) check("OWN-06", `${issues[i].key} reaches review`, /IN_REVIEW|AWAITING_REVIEW/.test(e?.phase || ""), e?.phase);
  await shot("owner-03-in-review");

  // Fresh start for the fifth: a new attempt, the earlier one is kept.
  const stoppedPhase = await settle(fifth.id, 60000);
  const req = { issueId: fifth.id, issueKey: fifth.key, projectId: PROJECT, projectName: project.name, title: fifth.title, description: "Backend and frontend health monitoring.", acceptanceCriteria: criteria, assigneeId: developer.id, reviewerId: reviewer.id, repositories: project.repositories.map((r) => ({ id: r.id, name: r.name, path: r.path })), comments: [], requestId: await evaluate("crypto.randomUUID()"), fresh: true };
  const fresh = await bridge(`window.go.cmd.IssueRuntime.StartIssue(${js(req)})`);
  check("OWN-07", "a fresh start of the stopped execution begins attempt 2", fresh && !fresh.error, js({ before: stoppedPhase?.phase, after: fresh?.phase, attempt: fresh?.attempt, err: fresh?.error }));
  const fifthFinal = await settle(fifth.id);
  check("OWN-07", "the second attempt reaches review", /IN_REVIEW|AWAITING_REVIEW/.test(fifthFinal?.phase || ""), fifthFinal?.phase);

  // Director accepts the lifecycle issue through the UI.
  await click("Work"); await sleep(800);
  await evaluate(`document.querySelector('[data-board-id="${issues[0].id}"]')?.click()`); await sleep(1500); await shot("owner-04-before-accept");
  const clicked = await click("Accept"); await sleep(1500);
  if (await evaluate(`!!document.querySelector("dialog, [role=dialog], .modal")`)) { await shot("owner-04b-accept-dialog"); await click("Accept"); await sleep(1500); }
  let accepted = await phase(issues[0].id);
  for (let i = 0; i < 20 && accepted?.phase !== "ACCEPTED"; i++) { await sleep(1000); accepted = await phase(issues[0].id); }
  check("OWN-08", "the Director accepts the lifecycle issue in the UI", accepted?.phase === "ACCEPTED", `${accepted?.phase} click=${js(clicked)}`);

  // Traces: through the API, then on screen.
  const rows = [];
  for (const issue of issues) {
    const e = await phase(issue.id);
    const view = await bridge(`window.go.cmd.ExecutionTracer.GetExecutionTrace(${js(issue.id)},0)`);
    const attempt = view.attempt;
    rows.push({ key: issue.key, title: issue.title, issueId: issue.id, executionId: e?.executionId || e?.id, phase: e?.phase, attempts: view.attempts?.map((a) => a.attempt + ":" + a.status), traceId: attempt?.traceId, spans: attempt?.spans?.length, simulated: attempt?.totals?.simulated, usageRecords: attempt?.totals?.records });
    check("OWN-09", `${issue.key} has persisted trace telemetry`, view.available && attempt?.spans?.length > 5, js(rows[rows.length - 1]));
  }
  const cmp = rows[4];
  check("OWN-10", "the comparison issue lists two attempts", (cmp.attempts || []).length >= 2, js(cmp.attempts));
  for (const [i, issue] of issues.entries()) {
    await click("Work"); await sleep(600);
    await evaluate(`document.querySelector('[data-board-id="${issue.id}"]')?.click()`); await sleep(1200);
    await evaluate(`document.querySelector('[data-view-trace="${issue.id}"]')?.click()`); await sleep(1800);
    await shot(`owner-trace-${i + 1}`);
    if (i === 4) { await click("Compare"); await sleep(600); await shot("owner-trace-5-compare"); }
  }
  // Restore the owner's project selection.
  await bridge(`window.go.cmd.IssueRuntime.SelectedProject(${js(process.env.OWNER_PROJECT || "p1")},true)`);
  check("OWN-11", "no page errors", errors.length === 0, js(errors.slice(0, 3)));
  writeFileSync(`${dir}/owner-acceptance-results.json`, JSON.stringify({ previousSelectedProject: previous, rows, results }, null, 2));
  console.log("SUMMARY", results.filter((r) => r.ok).length + "/" + results.length, "passed");
  if (results.some((r) => !r.ok)) process.exitCode = 1;
};
