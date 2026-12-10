// Drives the real desktop application (built with -tags agentmock) through the
// Health Service lifecycle in Chrome and records what the Director sees.
// Run with run.sh. Every assertion is on rendered DOM or persisted state read
// through the Wails bridge; the page is never reloaded until the restart check.
import { drag, probe, perf } from "./lib.mjs";
import { writeFileSync } from "node:fs";
import { execSync } from "node:child_process";

const ID1 = "10000000-0000-4000-8000-000000000001"; // approved first time
const ID2 = "10000000-0000-4000-8000-000000000002"; // carries a defect: revised once
const results = [];
// Resource sampling of the application process (the one listening on the dev port).
const samples = [];
const sampleApp = () => {
  try {
    const pid = execSync(`lsof -nP -iTCP:${process.env.AE_UI_PORT || 34120} -sTCP:LISTEN -t`).toString().trim().split("\n")[0];
    const [rss, cpu] = execSync(`ps -o rss=,%cpu= -p ${pid}`).toString().trim().split(/\s+/).map(Number);
    samples.push({ rssMiB: rss / 1024, cpu });
  } catch { /* the process may be between restarts */ }
};
const check = (id, name, ok, detail = "") => { results.push({ id, name, ok: !!ok, detail }); console.log(`${ok ? "PASS" : "FAIL"} ${id} ${name}${detail ? " — " + detail : ""}`); };

export default async ({ evaluate, screenshot, sleep, errors, click, text, waitFor }) => {
  const dir = process.env.DIR;
  const shot = (name) => screenshot(`${dir}/${name}.png`);
  const bridge = (expr) => evaluate(`(async()=>{try{return await ${expr}}catch(e){return {error:String(e)}}})()`);
  const board = () => evaluate(`Object.fromEntries([...document.querySelectorAll(".wk-column")].map(c=>[c.querySelector("header strong").textContent.trim(),[...c.querySelectorAll(".wk-card")].map(x=>x.dataset.boardId)]))`);
  const phase = async (id) => (await bridge(`window.go.cmd.IssueRuntime.GetIssueExecution("${id}")`));

  await waitFor("document.body.innerText.length>50"); await sleep(2000);
  await click("Work"); await sleep(800);
  await shot("01-board-todo");
  let b = await board();
  check("E2E-06", "both issues start in Todo", b["Todo"]?.length === 2 && b["In Progress"]?.length === 0, JSON.stringify(Object.fromEntries(Object.entries(b).map(([k, v]) => [k, v.length]))));

  // E2E-11 (UI): two executions start together while the page is observed.
  await probe(evaluate);
  check("E2E-06", "drag Todo -> In Progress starts issue 1", await drag(evaluate, ID1, "In Progress"));
  check("E2E-11", "drag Todo -> In Progress starts issue 2", await drag(evaluate, ID2, "In Progress"));
  await sleep(1500);
  b = await board();
  check("E2E-06", "cards moved to In Progress by the drag", b["In Progress"]?.length === 2, JSON.stringify(b["In Progress"]));

  // E2E-08: open issue 1 and watch it change without any reload.
  await evaluate(`document.querySelector('[data-board-id="${ID1}"]')?.click()`); await sleep(800);
  const steps = [];
  const clickLatency = [];
  for (let i = 0; i < 80; i++) {
    const t = await text();
    steps.push((t.match(/Working, step/g) || []).length);
    sampleApp();
    if (i % 5 === 2) {
      for (const tab of ["Collaboration", "Activity"]) {
        const t0 = Date.now(); const clicked = await click(tab);
        await waitFor("document.body.innerText.length>0", 2000); clickLatency.push(Date.now() - t0); if (!clicked) break;
      }
    }
    if (/Ready for (your )?review/.test(t)) break;
    await sleep(400);
  }
  const grew = steps.some((n, i) => i > 0 && n > steps[i - 1]) && Math.max(...steps) >= 1;
  check("E2E-08", "activity lines appear while the agent is still running (no reload)", grew, `samples=${steps.filter((v, i) => i === 0 || v !== steps[i - 1]).join(",")}`);
  await shot("02-detail-live");

  const reached = await waitFor(`/Ready for (your )?review/.test(document.body.innerText)`, 90000);
  check("E2E-06", "issue 1 reaches ready for review by itself", reached);
  const ex1 = await phase(ID1);
  check("E2E-06", "issue 1: implement then independent review, no Director step", ex1.runs?.map((r) => r.purpose).join() === "implement,review", ex1.runs?.map((r) => r.purpose).join());
  await click("Activity"); await sleep(500); await shot("03-activity");
  await click("Collaboration"); await sleep(600); await shot("04-collaboration");
  const collab = await text();
  check("E2E-08", "Collaboration shows the handoff and the review verdict", /Handoff/.test(collab) && /Approved|approved/.test(collab));
  const evidence = await evaluate(`({table:!!document.querySelector("[data-review-evidence] table"),rows:document.querySelectorAll("[data-review-evidence] tbody tr").length,raw:/\\[\\{"id":"AC-/.test(document.body.innerText)})`);
  check("A03", "review evidence is a readable criteria table, not raw JSON", evidence.table && evidence.rows >= 5 && !evidence.raw, JSON.stringify(evidence));
  await click("Evidence"); await sleep(600);
  await evaluate(`document.querySelectorAll(".wk-properties details").forEach(d=>{d.open=true})`); await sleep(600);
  await shot("05-changes-evidence");
  const ev = await text();
  check("E2E-12", "Changes & evidence lists both repositories' commands with results", /go test \.\/\.\.\./.test(ev) && /node --test/.test(ev), "");
  await shot("06-diff");
  const diff = await evaluate(`[...document.querySelectorAll(".wk-properties details")].filter(d=>d.querySelector("summary")?.textContent.trim()==="Diff").map(d=>d.querySelector("pre")?.innerText).join("\\n")`);
  check("E2E-12", "the diff shows server.go and status.mjs", /server\.go/.test(diff) && /status\.mjs/.test(diff));

  // E2E-07: issue 2 is sent back by the reviewer and revised without the Director.
  let ex2;
  for (let i = 0; i < 240; i++) { ex2 = await phase(ID2); if (ex2.phase === "IN_REVIEW" || ex2.phase === "FAILED") break; await sleep(500); }
  const purposes = ex2.runs?.map((r) => r.purpose).join();
  check("E2E-07", "issue 2: review requested changes, revision ran, second review approved", purposes === "implement,review,revise,review" && ex2.reviews?.[0]?.verdict === "CHANGES_REQUESTED" && ex2.reviews?.[1]?.verdict === "APPROVED", purposes);
  check("E2E-07", "the issue waited for the Director instead of finishing itself", ex2.phase === "IN_REVIEW");

  const during = await perf(evaluate);
  const resources = { samples: samples.length, maxRssMiB: Math.max(...samples.map((x) => x.rssMiB)), meanCpuPercent: samples.reduce((a, x) => a + x.cpu, 0) / Math.max(samples.length, 1), maxCpuPercent: Math.max(...samples.map((x) => x.cpu)) };
  console.log("resources", JSON.stringify(resources));
  check("E2E-11", "UI stayed responsive under two concurrent streaming executions", during.p95 < 100 && during.longTasks < 50, JSON.stringify(during));
  check("E2E-11", "tab switches stayed fast while streaming", Math.max(...clickLatency) < 1000, `max ${Math.max(...clickLatency)} ms over ${clickLatency.length} clicks`);

  // E2E-12: the Director accepts issue 1 in the UI.
  await click("Back to issues"); await evaluate(`document.querySelector("[data-board-close]")?.click()`); await sleep(800);
  await evaluate(`document.querySelector('[data-board-id="${ID1}"]')?.click()`); await sleep(800);
  await shot("07-before-accept");
  await click("Execution"); await sleep(600);
  const accepted = await click("Accept & Deliver");
  await waitFor(`!!document.querySelector(".wk-delivery-modal .wk-primary:not([disabled])")`, 20000);
  await shot("07b-accept-dialog");
  await evaluate(`document.querySelector(".wk-delivery-modal .wk-primary:not([disabled])")?.click()`);
  check("E2E-12", "Accept button is offered only after review", accepted);
  const done = await waitFor(`/Accepted|Done/.test(document.body.innerText)`, 30000);
  await sleep(800); await shot("08-after-accept");
  const ex1b = await phase(ID1);
  check("E2E-12", "issue 1 is Accepted and Done after the Director's click", done && ex1b.phase === "ACCEPTED", ex1b.phase);
  const board2 = await bridge(`window.go.cmd.IssueRuntime.ListWorkingIssues().then(l=>Object.fromEntries(l.map(i=>[i.id.slice(-1),i.status])))`);
  check("E2E-12", "board statuses persisted: 1 DONE, 2 IN_REVIEW", board2["1"] === "DONE" && board2["2"] === "IN_REVIEW", JSON.stringify(board2));

  // E2E-13: Insights shows persisted usage and cost, labelled as an estimate.
  await click("Insights"); await sleep(1200); await shot("09-insights-executions");
  const ins = await text();
  check("E2E-13", "Insights lists the executions", /HLTH/.test(ins) || /health/i.test(ins));
  await click("Usage & Cost"); await sleep(1200); await shot("10-insights-usage");
  const usage = await text();
  check("E2E-13", "Usage & Cost shows reported tokens", /1,?200/.test(usage) || /340/.test(usage), usage.replace(/\s+/g, " ").slice(0, 300));

  // E2E-13: a budget below the reported cost of issue 2 (4 runs, $0.0168) warns
  // and stops nothing. The budget is stored in whole cents: 1 cent = $0.01.
  const saved = await bridge(`window.go.cmd.IssueRuntime.WorkingDesktopSettings({budgetCents:1,currency:"USD"},false,true)`);
  check("E2E-13", "a one-cent budget is stored", saved.budgetCents === 1, JSON.stringify(saved));
  await evaluate("location.reload()"); await sleep(3500); await waitFor("document.body.innerText.length>50");
  await click("Work"); await sleep(800);
  await evaluate(`document.querySelector('[data-board-id="${ID2}"]')?.click()`); await sleep(1200);
  const warn = await text(); await shot("10b-budget-warning");
  check("E2E-13", "the issue over budget shows a warning", /budget/i.test(warn), (warn.match(/[^\n]*budget[^\n]*/i) || [""])[0]);
  const ex2b = await phase(ID2);
  check("E2E-13", "the warning stops nothing: the execution stays In Review", ex2b.phase === "IN_REVIEW", ex2b.phase);
  await bridge(`window.go.cmd.IssueRuntime.WorkingDesktopSettings({budgetCents:0,currency:"USD"},false,true)`);

  // E2E-TRC: the Execution Tracer serves the persisted telemetry of these real runs.
  const tv1 = await bridge(`window.go.cmd.ExecutionTracer.GetExecutionTrace("${ID1}",0)`);
  const kinds = (v) => Object.fromEntries((v?.attempt?.spans || []).reduce((m, x) => m.set(x.kind, (m.get(x.kind) || 0) + 1), new Map()));
  check("E2E-TRC", "the trace API returns the persisted attempt of issue 1", tv1.available && tv1.attempt?.spans?.length > 5 && tv1.attempt.finalized, JSON.stringify({ status: tv1.attempt?.status, spans: tv1.attempt?.spans?.length, kinds: kinds(tv1) }));
  const tv2 = await bridge(`window.go.cmd.ExecutionTracer.GetExecutionTrace("${ID2}",0)`);
  const k2 = kinds(tv2);
  check("E2E-TRC", "the revised issue records a revision and two reviews", tv2.available && k2.REVISION >= 1 && k2.REVIEW >= 2, JSON.stringify(k2));
  check("E2E-TRC", "scripted usage is flagged simulated and never priced as zero", tv2.attempt?.totals?.simulated === true && tv2.attempt.usage.every((u) => u.costMicroUsd === null || u.costMicroUsd > 0), JSON.stringify(tv2.attempt?.totals));
  check("E2E-TRC", "unknown issue yields an honest empty view", (await bridge(`window.go.cmd.ExecutionTracer.GetExecutionTrace("no-such-issue",0)`)).available === false);
  await evaluate(`document.querySelector('[data-view-trace="${ID2}"]')?.click()`); await sleep(1800);
  const tui = await text(); await shot("10c-tracer");
  check("E2E-TRC", "the Tracer screen renders the real trace, labelled simulated", /Agent turns/.test(tui) && /Simulated/.test(tui) && /execution\.run/.test(tui) && !/Illustrative budget/.test(tui), (tui.match(/[^\n]*Simulated[^\n]*/) || [""])[0]);

  // E2E-10 (UI): reload the page and the history is still there.
  await evaluate("location.reload()"); await sleep(3500); await waitFor("document.body.innerText.length>50");
  await click("Work"); await sleep(1000);
  b = await board();
  check("E2E-10", "after a reload the board and history come from SQLite", b["Done"]?.includes(ID1) && b["In Review"]?.includes(ID2), JSON.stringify(Object.fromEntries(Object.entries(b).map(([k, v]) => [k, v.length]))));
  await shot("11-board-after-reload");
  check("PERF", "no page errors during the run", errors.length === 0, JSON.stringify(errors.slice(0, 3)));
  writeFileSync(`${dir}/ui-e2e-results.json`, JSON.stringify({ results, perf: { whileRunning: during, appProcess: resources }, clickLatencyMs: clickLatency, errors }, null, 2));
  console.log("perf", JSON.stringify(during));
  console.log(`SUMMARY ${results.filter((r) => r.ok).length}/${results.length} passed`);
  if (results.some((r) => !r.ok)) process.exitCode = 1;
};
