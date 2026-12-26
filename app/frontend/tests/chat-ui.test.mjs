import assert from "node:assert/strict";
import {boot,cleanup,defaultBackend,settle} from "./harness/app-harness.mjs";

// Conversation navigation and the Session Monitor in the real app shell.
// Rex's list arrives late, so its render lands while the Owner is typing.
let releaseRex;
const rexList=new Promise(r=>{releaseRex=r;});
const conversations={
 7:[{id:11,agent_id:7,project_id:0,title:"Fix import bug",archived:false,messages:2,updated_at:"2026-12-20T10:00:00Z"},{id:12,agent_id:7,project_id:0,title:"Plan release",archived:false,messages:2,updated_at:"2026-12-19T10:00:00Z"}],
 8:[{id:21,agent_id:8,project_id:0,title:"Review cache layer",archived:false,messages:2,updated_at:"2026-12-20T10:00:00Z"},{id:22,agent_id:8,project_id:0,title:"Old spike",archived:true,messages:2,updated_at:"2026-12-01T10:00:00Z"}],
};
let confirmDelete=false;
const deletions=[];
const backend=defaultBackend({HarnessConsole:{
 Confirm:async (message,action)=>{assert.match(message,/Permanently delete/);assert.equal(action,"Delete");return confirmDelete},
 DeleteChatConversation:async k=>{deletions.push(k);conversations[k.agent_id]=conversations[k.agent_id].filter(c=>c.id!==k.conversation_id)},
 ChatConversations:async k=>{if(k.agent_id===8)await rexList;return conversations[k.agent_id]??[];},
 ChatHistory:async k=>({agent_id:k.agent_id,harness:"CLAUDE",project_id:0,conversation_id:k.conversation_id,archived:false,repository_dir:"",messages:[{sender_type:"HUMAN",sender:"human",content:"Why does it fail?",created_at:"2026-12-20T10:00:00Z"},{sender_type:"AGENT",sender:"Emma",content:"The module path is wrong:\n\n```go\nmodule example.com/app\n```",created_at:"2026-12-20T10:00:05Z"}]}),
}});
try{
 const app=await boot(backend);
 const {doc,w}=app;
 await app.click('.app-rail [data-page="Chat"]');
 const sidebar=()=>doc.querySelector(".chat-context-sidebar");
 const search=()=>sidebar().querySelector("[data-conversation-search]");
 // Hidden, or inside a closed group (its summary aside), is not on screen.
 const visible=el=>{for(let e=el;e&&e!==sidebar();e=e.parentElement){if(e.hidden)return false;if(e!==el&&e.tagName==="DETAILS"&&!e.open&&!el.closest("summary"))return false;}return true;};
 const shownTitles=()=>[...sidebar().querySelectorAll(".conversation-row,[data-issue-chat]")].filter(visible).map(r=>r.dataset.conversationSearchText);
 const type=async value=>{const input=search();input.focus();input.value=value;input.dispatchEvent(new w.Event("input",{bubbles:true}));await settle(5);};

 // Groups and the search field. Rows carry no icon of their own.
 assert.ok(search(),"conversations can be searched");
 assert.deepEqual([...sidebar().querySelectorAll(".conversation-group-heading>span")].map(s=>s.textContent),["Direct messages","Working","Archived"]);
 assert.equal(sidebar().querySelectorAll(".conversation-row .chat-avatar,.conversation-row svg").length,0,"conversation rows have no icon");
 assert.deepEqual(shownTitles(),["Fix import bug","Plan release"],"only the open agent (the first, by default) lists its conversations");

 // Typing while a list loads: the render keeps the field, its focus and the caret.
 await type("cache");
 search().setSelectionRange(2,2);
 releaseRex();
 await settle(40);
 assert.equal(doc.activeElement,search(),"the search keeps focus across a render");
 assert.equal(search().value,"cache");
 assert.equal(search().selectionStart,2);
 assert.deepEqual(shownTitles(),["Review cache layer"],"a search reaches agents that are not open");
 assert.ok(visible(sidebar().querySelector('[data-agent-chat="8"]')),"the matching agent shows");
 assert.ok(!visible(sidebar().querySelector('[data-agent-chat="7"]')),"an agent without matches hides");
 assert.ok(!visible(sidebar().querySelector('[data-conversation-group="working"]')),"an empty group hides");

 await type("spike");
 assert.deepEqual(shownTitles(),["Rex Old spike"],"archived conversations name their agent");
 assert.equal(sidebar().querySelector('[data-conversation-group="archived"]').open,true,"a match opens the Archived group");

 await type("emma");
 assert.deepEqual(shownTitles(),[],"an agent name matches the agent row");
 assert.ok(visible(sidebar().querySelector('[data-agent-chat="7"]')));

 await type("no such thing");
 assert.ok(visible(sidebar().querySelector(".conversation-search-empty")),"no match says so");

 search().dispatchEvent(new w.KeyboardEvent("keydown",{key:"Escape",bubbles:true}));
 await settle(5);
 assert.equal(search().value,"");
 assert.ok(!visible(sidebar().querySelector(".conversation-search-empty")));
 assert.deepEqual(shownTitles().filter(t=>!t.startsWith("Rex ")),["Fix import bug","Plan release"],"clearing restores the normal view");
 assert.ok(!visible(sidebar().querySelector('[data-conversation-list-for="8"]')),"other agents' lists close again");

 // Opening an agent shows its conversations; the search text survives navigation.
 await type("plan");
 await app.click('[data-agent-chat="8"]');
 await settle(40);
 assert.equal(search().value,"plan");
 assert.deepEqual(shownTitles(),["Plan release"]);
 await type("");
 assert.deepEqual(shownTitles(),["Review cache layer"],"the newly opened agent lists its conversations");
 await app.click('[data-agent-chat="7"]');
 await settle(40);

 // Compact header, readable timeline and the Session Monitor.
 const header=doc.querySelector(".chat-header");
 assert.ok(header?.querySelector(".chat-header-title strong"),"compact one-row header");
 assert.ok(doc.querySelector(".chat-timeline [data-chat-jump]"),"jump to latest is available");
 assert.ok(doc.querySelector(".md-code [data-copy-code]"),"agent code blocks can be copied");
 assert.ok(doc.querySelector('.group-message [data-copy-message]'),"messages can be copied");
 const panel=doc.querySelector("#chat-members-panel");
 const handle=doc.querySelector(".members-resize-handle");
 assert.ok(panel&&!panel.hidden,"the Session Monitor opens beside the conversation");
 assert.ok(handle&&!handle.hidden,"and can be resized");
 assert.equal(handle.getAttribute("role"),"separator");
 const layout=doc.querySelector(".chat-members-layout");
 Object.defineProperty(layout,"clientWidth",{value:1200,configurable:true});
 handle.dispatchEvent(new w.KeyboardEvent("keydown",{key:"ArrowLeft",bubbles:true}));
 assert.equal(layout.style.getPropertyValue("--members-width"),"312px","arrow keys widen it");
 doc.querySelector("[data-toggle-chat-members]").click();
 await settle(2);
 assert.equal(panel.hidden,true,"the header control collapses it");
 assert.equal(handle.hidden,true,"a collapsed monitor has no resize edge");
 doc.querySelector("[data-toggle-chat-members]").click();
 await settle(2);
 // A render keeps the width chosen.
 await app.click('[data-conversation-select="12"]');
 await settle(40);
 assert.equal(doc.querySelector(".chat-members-layout").style.getPropertyValue("--members-width"),"312px");
 // Cancellation never calls the backend. Deleting from Archived works
 // without opening or changing the active conversation.
 await type("spike");
 const remove=()=>sidebar().querySelector('[data-conversation-action="delete"][data-conversation-id="22"]');
 assert.ok(remove());
 await app.click('[data-conversation-action="delete"][data-conversation-id="22"]');
 assert.equal(deletions.length,0);
 confirmDelete=true;
 await app.click('[data-conversation-action="delete"][data-conversation-id="22"]');
 await settle(40);
 assert.equal(deletions.length,1);
 assert.equal(deletions[0].conversation_id,22);
 assert.equal(deletions[0].agent_id,8);
 assert.equal(remove(),null);
 await type("");
 assert.ok(sidebar().querySelector('[data-conversation-select="12"]'));
 console.log("# Chat: grouped, searchable conversations, compact header, copy and jump controls, resizable Session Monitor passed");
}finally{
 await cleanup();
}
