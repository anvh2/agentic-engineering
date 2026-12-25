import assert from "node:assert/strict";
import {boot,cleanup,defaultBackend} from "./harness/app-harness.mjs";

const issue={id:42,key:"ANT-42",project_id:2,title:"Previously completed work",description:"",status:"DONE",priority:"HIGH",version:1,workspace_policy:"ISOLATED",commit_policy:"NO_COMMITS",assignee_id:7,reviewer_id:8};
const backend=defaultBackend({IssueRuntime:{
 ListProjects:async()=>[{id:1,name:"New project",key:"NEW",metadata:{},repositories:[]},{id:2,name:"Established project",key:"ANT",metadata:{},repositories:[]},{id:3,name:"Active project",key:"ACT",metadata:{},repositories:[]}],
 ListWorkingIssues:async()=>[issue,{...issue,id:43,project_id:3,key:"ACT-43",title:"Queued work",status:"TODO"}],
}});
try{
 const app=await boot(backend),doc=app.doc;
 const select=async id=>app.click('[data-switch-project="'+id+'"]');
 await select(1);
 assert.match(doc.querySelector(".ov-empty-state").textContent,/Ready to start working/);
 assert.equal(doc.querySelector(".ov-attention"),null,"no empty attention list");
 assert.equal(doc.querySelectorAll(".ov-quick button").length,3);
 assert.match(doc.querySelector(".ov-aside").textContent,/Start a conversation/);
 assert.match(doc.querySelector(".ov-aside").textContent,/Link a repository/);
 await app.click(".ov-empty-state [data-home-issue=new]");
 assert.match(doc.querySelector("#work-root").textContent,/New issue/i);
 await app.click('.app-rail [data-page="Overview"]');
 await select(2);
 assert.match(doc.querySelector(".ov-empty-state").textContent,/Nothing in your active queue/);
 assert.ok(doc.querySelector('.ov-empty-state [data-page="Objectives"]'));
 await select(3);
 assert.equal(doc.querySelector(".ov-empty-state"),null,"real work must retain the regular Overview");
 assert.match(doc.querySelector(".ov-main").textContent,/Queued work/);
 assert.match(doc.querySelector('[data-overview-empty-section="attention"]').textContent,/All clear/);
 assert.match(doc.querySelector('[data-overview-empty-section="executions"]').textContent,/No active executions/);
 assert.equal(doc.querySelector('[data-overview-empty-section="queue"]'),null,"queued work remains visible");
 assert.match(doc.querySelector('[data-overview-empty-section="agents"]').textContent,/No active agents/);
 assert.equal(backend.calls["IssueRuntime.StartIssue"]??0,0);
 assert.equal(backend.calls["HarnessConsole.NewChatConversation"]??0,0);
 console.log("Overview: new project and quiet queue empty states, project scoping, and original issue composer passed");
}finally{await cleanup();}
