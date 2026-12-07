// Leaves the isolated application running with one failed issue, so a person can
// drag it to Done. Usage: tests/ui/run.sh <new-empty-dir> hold.mjs; Ctrl+C ends.
import { drag } from "./lib.mjs";

const ID = "10000000-0000-4000-8000-000000000003";

export default async ({ evaluate, sleep, waitFor }) => {
  const IR = "window.go.cmd.IssueRuntime";
  await waitFor("document.body.innerText.length>50"); await sleep(2000);
  const base = (await evaluate(`${IR}.ListWorkingIssues()`))[0];
  await evaluate(`${IR}.SaveWorkingIssue(${JSON.stringify({ ...base, id: ID, issueKey: "HLTH", title: "Drag me to Done [fail]", revision: 0, status: "TODO", comments: [] })})`);
  await evaluate("location.reload()"); await sleep(3500);
  await evaluate(`document.querySelector('[data-page="Objectives"]')?.click()`); await sleep(1000);
  await drag(evaluate, ID, "In Progress");
  const failed = await waitFor(`(async()=>(await ${IR}.GetIssueExecution("${ID}")).phase==="FAILED")()`, 120000);
  if (!failed) throw new Error("the scripted execution did not fail");
  console.log('READY: in the application window, drag "Drag me to Done [fail]" from In Progress to Done. Ctrl+C ends.');
  await new Promise((resolve) => setTimeout(resolve, 2 ** 31 - 1));
};
