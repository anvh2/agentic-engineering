// U-04: a Direct Chat turn that waits on the Owner's permission shows that
// only inside the conversation. Once the Owner leaves Chat, nothing in the
// shell says an agent is blocked, and the request times out.
// U-10: dropping a card on In Progress (or picking that status) starts a paid
// native execution of both agents at once, with no confirmation.
import assert from "node:assert/strict";
import {boot,cleanup,defaultBackend,settle} from "./harness/app-harness.mjs";

const failures=[];
const check=async(name,fn)=>{try{await fn();console.log("ok  ",name)}catch(e){failures.push(name);console.log("FAIL",name,"\n     ",e.message.split("\n")[0])}};
let started=0;
const issue={id:41,key:"ANT-41",project_id:1,title:"Fix import",description:"",status:"TODO",priority:"NO_PRIORITY",version:1,workspace_policy:"ISOLATED",commit_policy:"NO_COMMITS",assignee_id:7,reviewer_id:8};
let confirmAnswer=false;
const asked=[];
const backend=defaultBackend({
 IssueRuntime:{ListWorkingIssues:async()=>[issue],StartIssue:async()=>{started++;return {issue_id:41,project_id:0,phase:"PREPARING",active:true,attempt:1,metadata:{},metrics:{current:{},historical:{}},assignee:{},reviewer:{},repositories:[],runs:[],commands:[]}},GetIssueExecution:async()=>({}),IssueConversation:async()=>({messages:[]})},
 HarnessConsole:{
  NewChatConversation:async()=>({id:1,title:"New conversation",archived:false,messages:0}),
  ChatConversations:async()=>[{id:1,title:"New conversation",archived:false,messages:0}],
  RunAgentContextChat:()=>new Promise(()=>{}),
  Confirm:async(message,button)=>{asked.push({message,button});return confirmAnswer},
 },
});
try{
 const app=await boot(backend);
 // U-04
 await app.click('[data-page="Chat"]');
 const prompt=app.doc.querySelector("#agent-chat-prompt");
 prompt.value="run the tests";
 prompt.dispatchEvent(new app.w.Event("input",{bubbles:true}));
 await app.click("[data-agent-send]");
 await settle(30);
 await app.emit("native-chat",{name:"CLAUDE",key:{agent_id:7,harness:"",project_id:1,conversation_id:1},kind:"permission",body:JSON.stringify({id:"p1",title:"Run go test ./...",options:[{id:"a",name:"Allow once",kind:"allow_once"}]})});
 await check("precondition: the card shows in the conversation",()=>assert.ok(app.doc.querySelector("[data-permission-id=p1]")));
 await app.click('.rail-item[data-page="Overview"]');
 const shell=app.doc.querySelector(".desktop-shell").textContent;
 await check("U-04 outside Chat, the shell says an agent waits for the Owner's approval",()=>assert.match(shell,/approval|waiting for you|needs you/i,"no waiting indicator outside the transcript"));
 // U-10
 await app.click('.rail-item[data-page="Objectives"]');
 const column=[...app.doc.querySelectorAll(".wk-column")].find(c=>/In Progress/.test(c.textContent));
 const drop=new app.w.Event("drop",{bubbles:true});drop.preventDefault=()=>{};drop.dataTransfer={getData:()=>"41"};
 // QA-01: window.confirm is always false in the macOS WebView, so the
 // question must go through the native dialog binding.
 confirmAnswer=false;
 column.dispatchEvent(drop);
 await settle(30);
 await check("U-10 a drop on In Progress asks before starting a paid execution",()=>{assert.equal(asked.length,1,"no confirmation was asked through the native dialog");assert.equal(asked[0].button,"Start");assert.equal(started,0,"StartIssue was called "+started+" time(s) by a declined drag")});
 confirmAnswer=true;
 const again=new app.w.Event("drop",{bubbles:true});again.preventDefault=()=>{};again.dataTransfer={getData:()=>"41"};
 [...app.doc.querySelectorAll(".wk-column")].find(c=>/In Progress/.test(c.textContent)).dispatchEvent(again);
 await settle(30);
 await check("U-10 a confirmed drop starts the execution",()=>assert.equal(started,1,"StartIssue was called "+started+" time(s) after the Owner confirmed"));
 if(failures.length){console.log(failures.length+" failing");process.exitCode=1;}
}finally{await cleanup();}
