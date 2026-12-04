export default async ({ evaluate, sleep, waitFor }) => {
  await waitFor("document.body.innerText.length>50"); await sleep(1500);
  const ex = await evaluate(`window.go.cmd.IssueRuntime.GetIssueExecution(${JSON.stringify(process.env.ISSUE)}).then(e=>JSON.stringify({phase:e.phase,error:e.error,verification:e.verification,reviews:(e.reviews||[]).map(r=>({v:r.verdict,sum:r.summary.slice(0,600),ver:r.verification})),commands:(e.commands||[]).map(c=>({d:c.duty,n:c.agentName,cmd:c.command.slice(0,100),ok:c.succeeded,fail:c.failed,test:c.test})),repos:(e.repositories||[]).map(r=>({n:r.name,files:(r.files||[]).map(f=>f.path),delivery:r.delivery,snap:r.snapshotCommit?.slice(0,8)})),usage:(e.runs||[]).map(r=>({p:r.purpose,u:r.usage,sid:r.nativeSessionId}))}))`);
  console.log(ex);
};
