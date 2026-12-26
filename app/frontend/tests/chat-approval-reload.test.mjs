// QA-03: a reloaded conversation shows each stored permission or Decision
// card with what the Owner chose, never as a Failed or Running tool call.
import assert from "node:assert/strict";
import {boot,cleanup,defaultBackend,settle} from "./harness/app-harness.mjs";

const stored={conversation_id:1,title:"New conversation",messages:[{sender_type:"AGENT",sender:"Emma",content:"Stopped.",created_at:"2026-12-17T10:00:00Z",metadata:{blocks:[
 {kind:"APPROVAL",id:"permission:p1",label:"Permission: Bash: go test ./...",status:"FAILED",output:"The Owner declined it."},
 {kind:"APPROVAL",id:"decision:d1",label:"Decision: Pick a branch",status:"PENDING",output:"No answer was recorded."},
 {kind:"APPROVAL",id:"permission:p2",label:"Permission: Edit main.go",status:"COMPLETED",output:"The Owner allowed it once."},
]}}]};
const backend=defaultBackend({HarnessConsole:{
 ChatConversations:async()=>[{id:1,title:"New conversation",archived:false,messages:1}],
 ChatHistory:async()=>stored,
}});
try{
 const app=await boot(backend);
 await app.click('[data-page="Chat"]');
 await settle(40);
 const summaries=[...app.doc.querySelectorAll(".chat-tool summary")].map(s=>s.textContent);
 assert.equal(summaries.length,3,"stored approvals not shown: "+JSON.stringify(summaries));
 assert.match(summaries[0],/The Owner declined it/);
 assert.match(summaries[1],/No answer was recorded/);
 assert.match(summaries[2],/The Owner allowed it once/);
 for(const s of summaries)assert.doesNotMatch(s,/Failed|Running/,"approval reads as a tool status: "+s);
 console.log("ok   stored approvals say what the Owner chose");
}finally{await cleanup();}
