// Native commands share one plain style, attachments show with their
// message, and the composer stays open while the agent works.
import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
import {JSDOM} from "jsdom";

const dom=new JSDOM("<!doctype html><div id=root></div>");
const w=dom.window;
Object.assign(globalThis,{window:w,document:w.document,Element:w.Element,HTMLElement:w.HTMLElement});
// One bundle, so the views and the state they read share module instances.
const {outputFiles:[out]}=await build({stdin:{contents:['components/chat-view.ts','components/chat-composer.ts','components/chat-attachments.ts','pages/chat.ts'].map(f=>'export * from "./src/'+f+'";').join("")+'export {pendingAttachments,removeAttachment,addAttachments,maxAttachmentBytes} from "./src/services/chat-attachments.ts";export {conversation} from "./src/services/agent-chat.ts";',resolveDir:new URL("..",import.meta.url).pathname,loader:"ts"},bundle:true,format:"esm",platform:"browser",write:false,logLevel:"error",loader:{".css":"empty",".svg":"text",".png":"dataurl"}});
const ui=await import("data:text/javascript;base64,"+Buffer.from(out.text).toString("base64"));
const {renderMessage,renderChatComposer,renderPendingAttachments,markCommandReplies,renderDirectCommands}=ui;
const attachments=ui,agentChat=ui;
const root=w.document.getElementById("root");

test("a slash command and its output share one generic style",()=>{
 const marked=markCommandReplies([
  {author:"You",body:"/compact keep the test plan"},
  {author:"Emma",body:"Compacted.",markdown:true},
  {author:"You",body:"explain /etc/hosts"},
  {author:"Emma",body:"It maps names."},
 ]);
 assert.equal(marked[1].commandReply,"/compact");
 assert.equal(marked[3].commandReply,undefined,"a path in a sentence is not a command");
 root.innerHTML=marked.map(m=>renderMessage(m)).join("");
 const [prompt,reply,plain]=root.querySelectorAll(".group-message");
 assert.equal(prompt.querySelector(".chat-command-prompt code")?.textContent,"/compact");
 assert.equal(prompt.querySelector(".chat-command-prompt span")?.textContent,"keep the test plan");
 const card=reply.querySelector("details.chat-command-output");
 assert.equal(card?.querySelector("summary code")?.textContent,"/compact");
 assert.match(card?.textContent??"",/Compacted\./);
 assert.equal(card.open,false,"stored command output starts collapsed");
 assert.match(card.querySelector("summary")?.textContent??"",/Show output/);
 assert.equal(plain.querySelector(".chat-command-prompt"),null);
});

test("an output the Owner expanded stays expanded after a re-render",()=>{
 const m={author:"Emma",body:"ctx",commandReply:"/context",at:"2026-12-25T10:00:00Z"};
 ui.expandedCommandOutputs.add(m.at+"|/context");
 root.innerHTML=renderMessage(m);
 assert.equal(root.querySelector("details.chat-command-output").open,true);
 ui.expandedCommandOutputs.clear();
 root.innerHTML=renderMessage(m);
 assert.equal(root.querySelector("details.chat-command-output").open,false);
});

test("side questions show their answer only to the Owner, with a dismiss button",()=>{
 root.innerHTML=ui.renderSideQuestions([{id:"s1",question:"why go.mod?",pending:true},{id:"s2",question:"and tests?",answer:"**Because** of the module path.",pending:false},{id:"s3",question:"x",error:"No answer was returned.",pending:false}]);
 const cards=root.querySelectorAll(".chat-side");
 assert.equal(cards.length,3);
 assert.match(cards[0].textContent,/Answering in a separate session/);
 assert.equal(cards[1].querySelector("strong")?.textContent,"Because");
 assert.match(cards[1].textContent,/not added to the conversation/);
 assert.equal(cards[2].querySelector(".chat-error")?.textContent,"No answer was returned.");
 assert.equal(cards[1].querySelector("[data-side-dismiss]")?.dataset.sideDismiss,"s2");
});

test("the live reply to a command keeps its stream target inside the command card",()=>{
 root.innerHTML=renderMessage({author:"Emma",body:""},{agent:"CLAUDE",activity:"",blocks:[{kind:"text",text:"Working"}],command:"/review"});
 const live=root.querySelector("[data-chat-live]");
 assert.ok(live?.closest(".chat-command-output"),"streamed output lands in the card");
 assert.equal(root.querySelector("details.chat-command-output").open,true,"a streaming reply stays open");
});

test("files sent with a message are shown with it, images as thumbnails",()=>{
 root.innerHTML=renderMessage({author:"You",body:"look",attachments:[{name:"shot.png",mime:"image/png",size:2048,preview:"data:image/png;base64,AA=="},{name:"run.log",mime:"text/plain",size:12}]});
 const chips=root.querySelectorAll(".chat-attachment");
 assert.equal(chips.length,2);
 assert.ok(chips[0].querySelector("img"));
 assert.equal(chips[1].querySelector(".chat-attachment-name")?.textContent,"run.log");
});

test("messages sent while the agent works say how they were handled",()=>{
 root.innerHTML=renderMessage({author:"You",body:"also this",steered:true})+renderMessage({author:"You",body:"and this",queued:true});
 const [steered,held]=root.querySelectorAll(".group-message");
 assert.match(steered.querySelector(".chat-message-state")?.textContent??"",/during the turn/);
 assert.ok(held.classList.contains("queued"));
 assert.match(held.querySelector(".chat-message-state")?.textContent??"",/sent when the turn ends/);
});

test("while the agent works the composer takes text and offers Stop and Send",()=>{
 root.innerHTML=renderChatComposer({id:"p",placeholder:"Message",running:true,steer:true,send:"data-send",stop:"data-stop",attachments:""});
 assert.equal(root.querySelector("textarea").disabled,false);
 assert.ok(root.querySelector("[data-stop]"));
 assert.ok(root.querySelector("[data-send]"));
 assert.ok(root.querySelector("[data-chat-attach]"));
 root.innerHTML=renderChatComposer({id:"p",placeholder:"Message",running:true,send:"data-send",stop:"data-stop"});
 assert.equal(root.querySelector("textarea").disabled,true,"a composer without steer still waits");
 assert.equal(root.querySelector("[data-chat-attach]"),null);
});

test("files waiting in the composer can be removed one by one",()=>{
 attachments.pendingAttachments.set("k",[{id:"a1",name:"a.txt",mime:"text/plain",size:1,data:"YQ=="},{id:"a2",name:"b.png",mime:"image/png",size:1,data:"Yg==",preview:"data:image/png;base64,Yg=="}]);
 root.innerHTML=renderPendingAttachments("k");
 assert.deepEqual([...root.querySelectorAll("[data-attachment-remove]")].map(b=>b.dataset.attachmentRemove),["a1","a2"]);
 attachments.removeAttachment("k","a1");
 assert.deepEqual(attachments.pendingAttachments.get("k").map(a=>a.id),["a2"]);
 attachments.removeAttachment("k","a2");
 assert.equal(renderPendingAttachments("k"),"");
});

test("the composer refuses files over the limits and keeps the rest",async()=>{
 const file=(name,size)=>new w.File([new Uint8Array(size)],name,{type:"text/plain"});
 globalThis.FileReader=w.FileReader;
 const problem=await attachments.addAttachments("limits",[file("ok.txt",4),file("huge.bin",attachments.maxAttachmentBytes+1)]);
 assert.match(problem,/huge\.bin is larger than 20 MB/);
 assert.deepEqual(attachments.pendingAttachments.get("limits").map(a=>a.name),["ok.txt"]);
});

test("the command menu lists every native command the session listed",()=>{
 const c=agentChat.conversation("7","all");
 assert.match(renderDirectCommands("7","all","/"),/lists its native commands once its session starts/);
 c.lastResult={output:"",error:"",commands:[{name:"compact",description:"Compact the conversation",hint:"instructions"},{name:"review",description:"Review changes"},{name:"help",description:"native help"}]};
 root.innerHTML=renderDirectCommands("7","all","/");
 const names=[...root.querySelectorAll("[data-direct-command]")].map(b=>b.dataset.directCommand);
 assert.deepEqual(names,["btw","clear","help","status","usage","compact","review"],"own commands first, each name once");
 assert.equal(root.querySelector('[data-direct-command="compact"] .chat-command-hint')?.textContent,"instructions");
 root.innerHTML=renderDirectCommands("7","all","/re");
 assert.deepEqual([...root.querySelectorAll("[data-direct-command]")].map(b=>b.dataset.directCommand),["review"]);
 assert.equal(renderDirectCommands("7","all","/review now"),"","the menu closes once arguments are typed");
});
