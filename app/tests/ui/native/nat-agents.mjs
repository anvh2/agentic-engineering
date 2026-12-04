import { setValue } from "../natlib.mjs";
const agents = [
  ["Claude Developer", "m1-claude-dev", "Developer", "Claude", "sonnet"],
  ["Claude Reviewer", "m1-claude-rev", "Reviewer", "Claude", "sonnet"],
  ["Codex Developer", "m1-codex-dev", "Developer", "Codex", "gpt-6.1-sol"],
  ["Codex Reviewer", "m1-codex-rev", "Reviewer", "Codex", "gpt-6-sol"],
];
export default async ({ evaluate, screenshot, sleep, errors, click, text, waitFor }) => {
  await waitFor("document.body.innerText.length>50"); await sleep(2500);
  for (const [name, username, role, harness, model] of agents) {
    await click("Team"); await click("Agents"); await sleep(700);
    await click("← All agents");
    if (!(await click("+ New agent"))) { console.log("no new-agent button"); return; }
    await sleep(600);
    console.log(username, await setValue(evaluate, "#new-agent-name", name), await setValue(evaluate, "#new-agent-username", username),
      await setValue(evaluate, "#new-agent-role", role), await setValue(evaluate, "#new-agent-harness", harness), await setValue(evaluate, "#new-agent-model", model));
    console.log(" create", await click("Create agent")); await sleep(1500);
    console.log(" status", await evaluate(`document.querySelector("[data-profile-status]")?.textContent`));
  }
  await click("Team"); await click("Agents"); await click("← All agents"); await sleep(800);
  console.log((await text()).replace(/\s+/g, " ").slice(0, 900));
  await screenshot(process.env.DIR + "/agents.png");
};
