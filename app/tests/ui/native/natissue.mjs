import { setValue } from "../natlib.mjs";
// Creates an issue through the New issue form and, when asked, drags it to In Progress.
export async function createIssue({ evaluate, sleep, click, text, waitFor }, { title, description, criteria, assignee, reviewer, start }) {
  await click("Work"); await click("Working"); await sleep(900);
  await click("New issue"); await sleep(900);
  await setValue(evaluate, "#issue-title", title);
  await setValue(evaluate, "#issue-description", description);
  await click("+ Add acceptance criteria"); await sleep(300);
  await setValue(evaluate, "#issue-criteria", criteria);
  const choose = async (index, label) => {
    await evaluate(`[...document.querySelectorAll(".wk-overlay button, .wk-modal button")].filter(b=>/Unassigned/.test(b.textContent))[${index}]?.click()`); await sleep(400);
    return evaluate(`(()=>{const o=[...document.querySelectorAll(".wk-option")].find(b=>b.textContent.trim().endsWith(${JSON.stringify(label)}));if(!o)return false;o.click();return true})()`);
  };
  console.log("assignee", await choose(0, assignee), "reviewer", await choose(0, reviewer)); // after choosing the assignee, the reviewer is the first remaining Unassigned
  await sleep(400);
  console.log("create", await click("Create issue")); await sleep(1800);
  const issues = await evaluate(`window.go.cmd.IssueRuntime.ListWorkingIssues().then(l=>l.filter(i=>i.title.startsWith(${JSON.stringify(title.slice(0, 9))})).map(i=>({id:i.id,key:i.issueKey,status:i.status,title:i.title,assignee:i.assignee,reviewer:i.reviewer})))`);
  console.log(JSON.stringify(issues));
  return issues;
}
