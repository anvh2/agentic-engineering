import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
import {JSDOM} from "jsdom";

const dom=new JSDOM("<!doctype html><div id=root></div>",{pretendToBeVisual:true});
const w=dom.window;
const copied=[];
let clipboardFails=false;
Object.defineProperty(w.navigator,"clipboard",{value:{writeText:async t=>{if(clipboardFails)throw new Error("denied");copied.push(t);}}});
Object.assign(globalThis,{window:w,document:w.document,Element:w.Element,HTMLElement:w.HTMLElement});
Object.defineProperty(globalThis,"navigator",{value:w.navigator,configurable:true});

const bundle=async entry=>{
 const {outputFiles:[out]}=await build({entryPoints:[new URL("../src/"+entry,import.meta.url).pathname],bundle:true,format:"esm",platform:"browser",write:false,logLevel:"error",loader:{".css":"empty"}});
 return import("data:text/javascript;base64,"+Buffer.from(out.text).toString("base64"));
};
const {installChatActions,messageText,syncJumpToLatest,followDistance}=await bundle("components/chat-actions.ts");
const {renderMessage,renderChatView}=await bundle("components/chat-view.ts");

const root=w.document.getElementById("root");
installChatActions(root);
const settle=()=>new Promise(r=>setTimeout(r,0));
const click=async el=>{el.dispatchEvent(new w.MouseEvent("click",{bubbles:true}));await settle();};

test("a message copies its readable text without tools, cards or code bars",async()=>{
 const body="Plan:\n\n- read `go.mod`\n- run tests\n\n```go\nfunc main() {}\n```\n\nDone.";
 const blocks=[{kind:"text",text:body},{kind:"tool",id:"t1",label:"go test ./...",status:"completed",output:"ok"},{kind:"permission",id:"p1",title:"Run rm",status:"selected",options:[],optionId:""}];
 root.innerHTML=renderChatView({messages:[{author:"Emma",body,blocks,markdown:true}],composer:""});
 const article=root.querySelector(".group-message");
 assert.equal(messageText(article),"Plan:\n\nread go.mod\nrun tests\n\nfunc main() {}\n\nDone.");
 await click(article.querySelector("[data-copy-message]"));
 assert.equal(copied.at(-1),messageText(article));
 assert.equal(article.querySelector("[data-copy-message]").getAttribute("aria-label"),"Copied");
});

test("an agent reply has a visible Copy action under it; the Owner's message keeps the header button",async()=>{
 root.innerHTML=renderChatView({messages:[{author:"You",body:"Summarise the plan"},{author:"Emma",body:"The plan has **two** steps.",markdown:true}],composer:""});
 const [mine,reply]=root.querySelectorAll(".group-message");
 assert.ok(mine.querySelector("header [data-copy-message]"),"the Owner's message copies from its header");
 assert.equal(mine.querySelector(".message-actions"),null);
 assert.equal(reply.querySelector("header [data-copy-message]"),null,"no hidden hover button on a reply");
 const button=reply.querySelector(".message-actions [data-copy-message]");
 assert.equal(button.getAttribute("aria-label"),"Copy response");
 await click(button);
 assert.equal(copied.at(-1),"The plan has two steps.");
 assert.equal(button.querySelector("span").textContent,"Copied");
});

test("a command's reply copies the output inside its collapsed card",async()=>{
 root.innerHTML=renderChatView({messages:[{author:"Emma",body:"Context: 12k tokens",commandReply:"context",markdown:true}],composer:""});
 const reply=root.querySelector(".group-message");
 assert.ok(reply.querySelector("details.chat-command-output"));
 await click(reply.querySelector(".message-actions [data-copy-message]"));
 assert.equal(copied.at(-1),"Context: 12k tokens");
});

test("a code block copies exactly its source",async()=>{
 root.innerHTML=renderMessage({author:"Emma",body:"```ts\nconst a = \"<b>\"; // x\n```",markdown:true});
 const button=root.querySelector("[data-copy-code]");
 await click(button);
 assert.equal(copied.at(-1),"const a = \"<b>\"; // x");
 assert.equal(button.textContent,"Copied");
 clipboardFails=true;
 await click(root.querySelector("[data-copy-code]"));
 clipboardFails=false;
 assert.equal(root.querySelector("[data-copy-code]").dataset.copied,"false","a refused clipboard is reported, not claimed as copied");
});

test("live output has no copy control until its turn is stored",()=>{
 const html=renderChatView({messages:[],live:[{agent:"CLAUDE",author:"Emma",body:"working",activity:"Reading"}],composer:""});
 assert.doesNotMatch(html,/data-copy-message/);
});

test("jump to latest shows only while reading above the newest message",async()=>{
 root.innerHTML=renderChatView({title:"Emma",subtitle:"Developer · CLAUDE",messages:[{author:"You",body:"hi"}],composer:""});
 const transcript=root.querySelector(".chat-transcript"),jump=root.querySelector("[data-chat-jump]");
 let top=0;
 Object.defineProperty(transcript,"scrollHeight",{value:1000,configurable:true});
 Object.defineProperty(transcript,"clientHeight",{value:400,configurable:true});
 Object.defineProperty(transcript,"scrollTop",{get:()=>top,set:v=>{top=Math.min(v,600);},configurable:true});
 assert.equal(jump.hidden,true);
 top=100;
 transcript.dispatchEvent(new w.Event("scroll"));
 assert.equal(jump.hidden,false,"scrolled up to read");
 top=600-followDistance;
 syncJumpToLatest(transcript);
 assert.equal(jump.hidden,true,"close enough to follow new output");
 top=0;
 syncJumpToLatest(root);
 await click(jump);
 assert.equal(top,600);
 assert.equal(jump.hidden,true);
});

test("the header stays one compact row with the title and subtitle",()=>{
 const html=renderChatView({title:"ANT-12 · Fix import",subtitle:"In progress · Attempt 2",headerActions:"<button>x</button>",messages:[],composer:""});
 assert.match(html,/<div class="group-header chat-header">.*<div class="chat-header-title"><strong title="ANT-12 · Fix import">ANT-12 · Fix import<\/strong><small title="In progress · Attempt 2">In progress · Attempt 2<\/small><\/div><div class="chat-header-actions">/);
 assert.doesNotMatch(html,/style="display:flex;align-items:center;gap:12px;padding:12px 20px"/);
});
