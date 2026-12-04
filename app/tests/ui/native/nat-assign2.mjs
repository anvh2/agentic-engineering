const plan = { "CClaude Developer": ["quality", "architecture"], "CClaude Reviewer": ["quality"], "CCodex Developer": ["quality", "architecture"], "CCodex Reviewer": ["quality"] };
export default async ({ evaluate, screenshot, sleep, click, text, waitFor }) => {
  await waitFor("document.body.innerText.length>50"); await sleep(2500);
  for (const [agent, groups] of Object.entries(plan)) {
    await click("Team"); await click("Agents"); await click("← All agents"); await sleep(600);
    await click(agent); await sleep(1500);
    for (const sel of ["go", "typescript"].map((l) => `input[data-agent-language="${l}"]`).concat(groups.map((g) => `input[data-agent-knowledge-group="${g}"]`))) {
      await evaluate(`(()=>{const i=document.querySelector(${JSON.stringify(sel)}); if(i&&!i.checked) i.click();})()`); await sleep(700);
    }
    console.log(agent, await evaluate(`[...document.querySelectorAll("input[data-agent-language]:checked, input[data-agent-knowledge-group]:checked")].map(i=>i.dataset.agentLanguage||i.dataset.agentKnowledgeGroup)`));
  }
  const team = await evaluate(`window.go.cmd.IssueRuntime.ListTeamAgents().then(l=>l.filter(a=>a.username.startsWith("m1-")).map(a=>({u:a.username,role:a.role,h:a.harness,m:a.model,l:a.languages,g:a.assignedGroups})))`);
  console.log(JSON.stringify(team));
};
