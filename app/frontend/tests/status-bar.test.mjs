import assert from "node:assert/strict";
import {boot,cleanup,defaultBackend} from "./harness/app-harness.mjs";

// The usage item names what was reported: an amount, tokens only, or that
// the recorded turns reported nothing. "Unavailable" is never shown as an amount.
const execution=(id,usage)=>({issue_id:id,issue_key:"ANT-"+id,project_id:1,title:"Issue "+id,phase:"IMPLEMENTING",active:false,attempt:1,metadata:{},metrics:{current:{},historical:{}},repositories:[],commands:[],updated_at:"2026-12-23T10:00:00Z",
 runs:[{id:id*10,attempt_number:1,status:"COMPLETED",trigger:"START",participant:{duty:"ASSIGNEE",harness:"CLAUDE",agent_id:7,username:"emma"},usage}]});
const issue=id=>({id,key:"ANT-"+id,project_id:1,title:"Issue "+id,description:"",status:"IN_PROGRESS",priority:"NO_PRIORITY",version:1,workspace_policy:"ISOLATED",commit_policy:"NO_COMMITS"});
const usageText=async runs=>{
 const app=await boot(defaultBackend({IssueRuntime:{ListWorkingIssues:async()=>runs.map((_,i)=>issue(41+i)),ListIssueExecutions:async()=>runs.map((u,i)=>execution(41+i,u)),IssueConversation:async()=>({messages:[],attempts:[],has_more:false})}}));
 return app.doc.querySelector(".app-statusbar [data-status-usage]").textContent;
};
try{
 assert.match(await usageText([[]]),/Issue usage not reported/,"turns without usage say nothing was reported");
 assert.match(await usageText([[{harness:"CLAUDE",model:"m",output:1200,coverage:"COMPLETE"}]]),/Issue usage · 1[.,]?2k? output tokens|Issue usage · 1,200 output tokens/,"tokens without a cost show the tokens");
 assert.match(await usageText([[{harness:"CLAUDE",model:"m",output:10,cost_micro_usd:250000,coverage:"COMPLETE"}]]),/Issue usage \$0\.25/,"a reported cost shows the amount");
 console.log("# Status bar usage: not reported, tokens only and cost passed");
}finally{
 await cleanup();
}
