import { drag } from "../lib.mjs";
import { appendFileSync } from "node:fs";
// Starts an issue by dragging its card to In Progress, then watches the execution
// through the UI and the bridge until it settles. Logs one line per change.
export async function startAndWatch({ evaluate, screenshot, sleep, click, text, waitFor }, { id, tag, timeoutMin = 30, dir, start = true }) {
  const log = (s) => { const line = `${new Date().toISOString().slice(11, 19)} ${s}`; console.log(line); appendFileSync(`${dir}/${tag}.log`, line + "\n"); };
  await click("Work"); await click("Working"); await sleep(900);
  if (start) { log("drag " + (await drag(evaluate, id, "In Progress"))); await sleep(1500); }
  await evaluate(`document.querySelector('[data-board-id="${id}"]')?.click()`); await sleep(1200);
  let last = "";
  const end = Date.now() + timeoutMin * 60000;
  while (Date.now() < end) {
    const ex = await evaluate(`window.go.cmd.IssueRuntime.GetIssueExecution(${JSON.stringify(id)}).then(e=>({phase:e.phase,detail:e.detail,active:e.active,error:e.error,runs:(e.runs||[]).map(r=>r.purpose+":"+r.state),reviews:(e.reviews||[]).map(r=>r.verdict),msgs:(e.messages||[]).length,acts:(e.activity||[]).length}))`);
    const sig = JSON.stringify([ex.phase, ex.runs, ex.reviews, ex.error]);
    if (sig !== last) { log(`${ex.phase} | ${ex.detail} | runs=${(ex.runs || []).join(",")} reviews=${(ex.reviews || []).join(",")} msgs=${ex.msgs} acts=${ex.acts}${ex.error ? " ERROR=" + ex.error : ""}`); last = sig; await screenshot(`${dir}/${tag}-${ex.phase}.png`); }
    if (!ex.active && ex.phase && ex.phase !== "PREPARING") { log("settled: " + ex.phase); return ex; }
    await sleep(4000);
  }
  log("timeout waiting for the execution to settle"); return undefined;
}
