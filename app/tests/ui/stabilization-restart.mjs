// Runs after stabilization.mjs and a killed application: the manual completion
// and the failed execution it left alone must still be there, and the execution
// that was running is now interrupted and can be completed by hand.
import { readFileSync } from "node:fs";
import { completionDriver, completeByBothRoutes } from "./completion-lib.mjs";

const INTERRUPTED = "10000000-0000-4000-8000-000000000007";

export default async ({ evaluate, screenshot, sleep, send, click, waitFor }) => {
  const dir = process.env.DIR, js = JSON.stringify;
  const { expected, execution } = JSON.parse(readFileSync(`${dir}/stabilization-results.json`, "utf8"));
  const results = [];
  const check = (id, name, ok, detail = "") => { results.push(ok); console.log(`${ok ? "PASS" : "FAIL"} ${id} ${name}${detail ? " — " + detail : ""}`); };
  await waitFor("!!window.go?.cmd?.IssueRuntime && document.body.innerText.length>50"); await sleep(3000);
  const issue = (await evaluate("window.go.cmd.IssueRuntime.ListWorkingIssues()")).find((i) => i.id === expected.issue);
  check("F08", "after an application restart the issue is still Done with its reason", issue?.status === "DONE" && issue.completions?.[0]?.reason === expected.reason, issue?.status);
  const now = await evaluate(`window.go.cmd.IssueRuntime.GetIssueExecution(${js(expected.issue)})`);
  const then = JSON.parse(execution);
  check("F08", "the execution is still failed with the same runs and usage", now.phase === "FAILED" && js(now.runs.map((r) => [r.turnId, r.state, r.usage])) === js(then.runs.map((r) => [r.turnId, r.state, r.usage])), now.phase);
  await evaluate(`document.querySelector('[data-page="Objectives"]')?.click()`); await sleep(1500);
  await screenshot(`${dir}/stab-f08-after-restart.png`);
  check("F08", "the board shows it in Done after the restart", await evaluate(`[...document.querySelectorAll(".wk-column")].some(c=>c.querySelector("header strong")?.textContent.trim()==="Done"&&!!c.querySelector('[data-board-id="${expected.issue}"]'))`));
  const record = async (id) => (await evaluate("window.go.cmd.IssueRuntime.ListWorkingIssues()")).find((i) => i.id === id);
  const exec = (id) => evaluate(`window.go.cmd.IssueRuntime.GetIssueExecution(${js(id)})`);
  const recovered = await exec(INTERRUPTED);
  check("F08", "the execution that was running is reported as interrupted", recovered.phase === "INTERRUPTED" && !recovered.active, recovered.phase);
  const driver = completionDriver({ evaluate, send, sleep, click });
  await completeByBothRoutes(driver, { check: (id, name, ok, detail) => check(id, name, ok, detail), record, exec, click, sleep },
    { id: INTERRUPTED, label: "interrupted", situation: "was interrupted", cancelBy: "dropdown", confirmBy: "drag" });
  console.log(`SUMMARY ${results.filter(Boolean).length}/${results.length} passed`);
  if (!results.every(Boolean)) process.exitCode = 1;
};
