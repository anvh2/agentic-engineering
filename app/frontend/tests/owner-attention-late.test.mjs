// QA-02: a permission card that arrives while the Owner is already outside
// Chat. U-04 says the shell shows it "from any page", but the native-chat
// subscription only updates the Chat page, so the rail is not re-rendered.
import assert from "node:assert/strict";
import {boot,cleanup,defaultBackend,settle} from "./harness/app-harness.mjs";

const backend=defaultBackend({
 HarnessConsole:{
  NewChatConversation:async()=>({id:1,title:"New conversation",archived:false,messages:0}),
  ChatConversations:async()=>[{id:1,title:"New conversation",archived:false,messages:0}],
  RunAgentContextChat:()=>new Promise(()=>{}),
 },
});
let failed=false;
try{
 const app=await boot(backend);
 await app.click('[data-page="Chat"]');
 const prompt=app.doc.querySelector("#agent-chat-prompt");
 prompt.value="run the tests";
 prompt.dispatchEvent(new app.w.Event("input",{bubbles:true}));
 await app.click("[data-agent-send]");
 await settle(30);
 // The Owner leaves Chat while the turn runs; the card arrives afterwards.
 await app.click('.rail-item[data-page="Overview"]');
 await app.emit("native-chat",{name:"CLAUDE",key:{agent_id:7,harness:"",project_id:1,conversation_id:1},kind:"permission",body:JSON.stringify({id:"p1",title:"Run go test ./...",options:[{id:"a",name:"Allow once",kind:"allow_once"}]})});
 await settle(30);
 const shell=app.doc.querySelector(".desktop-shell").textContent;
 try{assert.match(shell,/approval|waiting for you|needs you/i,"no waiting indicator for a card that arrived outside Chat");console.log("ok   late card shows outside Chat")}
 catch(e){failed=true;console.log("FAIL late card shows outside Chat:",e.message.split("\n")[0])}
 if(failed)process.exitCode=1;
}finally{await cleanup();}
