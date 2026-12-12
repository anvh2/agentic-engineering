// Runs issue after issue through the real desktop application and measures what
// each round leaves behind. Run with run.sh; SOAK_ROUNDS sets the length:
//   SOAK_ROUNDS=20 AE_MOCK_PACE_MS=50 tests/ui/run.sh <empty-dir> soak.mjs
// Page numbers are taken after a forced collection. Growth is judged from the
// second quarter to the last one, so warm-up is not mistaken for a leak. An issue
// in review keeps its worktrees locked, which is one open file per worktree: those
// are expected while it waits and must be gone once it is stopped.
import { drag } from "./lib.mjs";
import { writeFileSync } from "node:fs";
import { execFileSync } from "node:child_process";

const rounds = Number(process.env.SOAK_ROUNDS || 12);
const port = process.env.AE_UI_PORT || 34120;
const seeded = "10000000-0000-4000-8000-000000000001";
const id = (n) => `20000000-0000-4000-8000-${String(n).padStart(12, "0")}`;
const run = (command, ...args) => { try { return execFileSync(command, args, { encoding: "utf8", maxBuffer: 64 << 20 }).trim(); } catch (e) { return (e.stdout || "").trim(); } };
const worktreesPerIssue = 4; // two roles in two repositories
const lines = (text) => (text ? text.split("\n").length : 0);

// RSS also counts memory the application has freed and macOS has not taken back.
// The physical footprint does not, so judge memory growth by it. Null when the
// tool does not report it.
const footprintMiB = (pid) => {
  const [, size, unit] = run("footprint", "-p", pid).match(/Footprint: ([\d.]+) (KB|MB|GB)/) ?? [];
  return size ? Math.round(Number(size) * { KB: 1 / 1024, MB: 1, GB: 1024 }[unit]) : null;
};

const processSample = () => {
  const pid = run("lsof", "-nP", `-iTCP:${port}`, "-sTCP:LISTEN", "-t").split("\n")[0];
  const parents = run("ps", "-axo", "pid=,ppid=").split("\n").map((row) => row.trim().split(/\s+/));
  const tree = [pid];
  for (let i = 0; i < tree.length; i++) tree.push(...parents.filter(([, parent]) => parent === tree[i]).map(([child]) => child));
  return {
    rssMiB: Math.round(Number(run("ps", "-o", "rss=", "-p", pid)) / 1024),
    footprintMiB: footprintMiB(pid),
    threads: lines(run("ps", "-M", "-p", pid)) - 1,
    files: lines(run("lsof", "-nP", "-p", pid)) - 1,
    children: tree.length - 1,
    locks: run("lsof", "-nP", "-p", pid).split("\n").filter((row) => row.endsWith("/agentic-engineering.lock")).length,
  };
};

export default async ({ evaluate, sleep, send, errors, click, waitFor }) => {
  const js = JSON.stringify, failures = [], samples = [];
  const check = (name, ok, detail = "") => { if (!ok) failures.push(name); console.log(`${ok ? "PASS" : "FAIL"} SOAK ${name}${detail ? " — " + detail : ""}`); };
  const bridge = (call) => evaluate(`(async()=>{try{return {ok:await window.go.cmd.IssueRuntime.${call}}}catch(e){return {err:String(e)}}})()`);
  const pageSample = async () => {
    await send("HeapProfiler.collectGarbage");
    const metrics = Object.fromEntries((await send("Performance.getMetrics")).result.metrics.map((m) => [m.name, m.value]));
    return { heapMiB: +(metrics.JSHeapUsedSize / 1048576).toFixed(1), nodes: metrics.Nodes, listeners: metrics.JSEventListeners };
  };

  await send("Performance.enable");
  await waitFor("document.body.innerText.length>50"); await sleep(2000);
  const base = (await bridge("ListWorkingIssues()")).ok.find((issue) => issue.id === seeded);

  // The page only knows the issues it loaded, and a reload in every round would
  // hide a leak, so all issues exist before the one reload.
  for (let round = 1; round <= rounds; round++) {
    // A new issue gives the key's prefix and none of the seeded one's progress.
    const issue = { ...base, id: id(round), issueKey: base.issueKey.split("-")[0], title: `Soak round ${round}`, revision: 0, status: "TODO", comments: [], completions: [] };
    const saved = await bridge(`SaveWorkingIssue(${js(issue)})`);
    if (saved.err) { throw new Error(`issue ${round} is not created: ${saved.err}`); }
  }
  await evaluate("location.reload()"); await sleep(3000); await waitFor("document.body.innerText.length>50");

  let finished = 0;
  for (let round = 1; round <= rounds; round++) {
    const issue = { id: id(round) };
    await click("Work");
    await waitFor(`!!document.querySelector('[data-board-id="${issue.id}"]')`, 15000);
    if (!(await drag(evaluate, issue.id, "In Progress"))) { check(`round ${round} starts`, false); break; }
    await sleep(400);
    await evaluate(`document.querySelector('[data-board-id="${issue.id}"]')?.click()`);
    let execution;
    for (let i = 0; i < 240; i++) {
      execution = (await bridge(`GetIssueExecution(${js(issue.id)})`)).ok;
      if (execution && !execution.active && ["IN_REVIEW", "FAILED"].includes(execution.phase)) break;
      if (i % 4 === 1) for (const tab of ["Activity", "Collaboration", "Evidence"]) await click(tab);
      await sleep(500);
    }
    if (execution?.phase === "IN_REVIEW") finished++;
    for (const page of ["Insights", "Work"]) { await click(page); await sleep(400); }
    await evaluate(`document.querySelector("[data-board-close]")?.click()`); await sleep(1500);
    samples.push({ round, ...processSample(), ...(await pageSample()) });
    console.log("sample", js(samples[samples.length - 1]));
  }

  check("every round reaches review", finished === rounds, `${finished}/${rounds}`);
  const quarter = Math.max(1, Math.floor(samples.length / 4));
  const mean = (rows, key) => rows.reduce((sum, row) => sum + row[key], 0) / rows.length;
  const growth = (key) => [mean(samples.slice(quarter, 2 * quarter), key), mean(samples.slice(-quarter), key)];
  // Each round adds a card and a history, so a little growth is real data.
  if (samples.length >= 8) {
    for (const sample of samples) sample.otherFiles = sample.files - sample.locks;
    for (const [key, allowed] of [["threads", 10], ["otherFiles", 15], ["children", 0], ["listeners", 200]]) {
      const [early, late] = growth(key);
      check(`${key} do not accumulate`, late - early <= allowed, `${early.toFixed(1)} → ${late.toFixed(1)}`);
    }
  }
  const last = samples[samples.length - 1];
  check("only issues in review hold worktree locks", last?.locks === finished * worktreesPerIssue, `${last?.locks} for ${finished} issues`);
  for (let round = 1; round <= finished; round++) {
    const stopped = await bridge(`StopIssue(${js(id(round))})`);
    if (stopped.err) check(`issue ${round} stops`, false, stopped.err);
  }
  await sleep(2000);
  const after = processSample();
  console.log("stopped", js(after));
  check("stopping the issues releases every lock", after.locks === 0, `${after.locks} left`);
  check("no page errors", errors.length === 0, js(errors.slice(0, 3)));
  writeFileSync(`${process.env.DIR}/soak-results.json`, js({ rounds, finished, samples, failures }));
  console.log(`SUMMARY ${failures.length ? "failed: " + failures.join(", ") : "passed"}`);
  if (failures.length) process.exitCode = 1;
};
