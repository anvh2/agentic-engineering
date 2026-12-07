// Runs after stabilization.mjs and an application restart: the manual
// completion and the failed execution it left alone must both still be there.
import { readFileSync } from "node:fs";

export default async ({ evaluate, screenshot, sleep, waitFor, text }) => {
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
  check("F08", "the board shows it in Done after the restart", await evaluate(`[...document.querySelectorAll(".wk-column")].some(c=>c.querySelector("header strong")?.textContent.trim()==="Done"&&!!c.querySelector('[data-board-id="${expected.issue}"]'))`), (await text()).slice(0, 0));
  console.log(`SUMMARY ${results.filter(Boolean).length}/${results.length} passed`);
};
