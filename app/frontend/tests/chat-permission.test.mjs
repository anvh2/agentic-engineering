import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"chat-permission-"));
try{
 const events=join(dir,"chat-permission.mjs"),view=join(dir,"chat-view.mjs");
 await build({entryPoints:[join(root,"src/services/chat-permission.ts")],bundle:true,platform:"node",format:"esm",outfile:events,logLevel:"error"});
 await build({entryPoints:[join(root,"src/components/chat-view.ts")],bundle:true,platform:"node",format:"esm",outfile:view,logLevel:"error",loader:{".svg":"text",".png":"dataurl"}});
 const {permissionEvent}=await import(pathToFileURL(events).href);
 const {renderPermission,permissionOutcome,renderChatView,renderMessage}=await import(pathToFileURL(view).href);

 const turn={blocks:[],activity:"Codexing…"};
 const request={id:"r1",title:"Edit <README.md>",tool_kind:"edit",input:"patch",options:[{id:"ok",name:"Allow once",kind:"allow_once"},{id:"no",name:"Reject",kind:"reject_once"}]};
 permissionEvent(turn,"permission",JSON.stringify(request));
 permissionEvent(turn,"permission",JSON.stringify(request));
 assert.equal(turn.blocks.length,1,"a request is shown once");
 assert.equal(turn.activity,"Waiting for your approval");
 const card=renderPermission(turn.blocks[0]);
 assert.match(card,/data-permission-request="r1" data-permission-option="ok"/);
 assert.match(card,/data-permission-option="no"/);
 assert.ok(!card.includes("<README.md>"),"titles are escaped");
 assert.ok(!/disabled/.test(card),"live choices are enabled");

 permissionEvent(turn,"permission-resolved",JSON.stringify({id:"unknown",outcome:"selected"}));
 assert.equal(turn.blocks[0].status,"pending","an unknown resolution is ignored");
 permissionEvent(turn,"permission-resolved",JSON.stringify({id:"r1",outcome:"selected",option_id:"no",option_kind:"reject_once"}));
 assert.equal(permissionOutcome(turn.blocks[0]),"Declined · Reject");
 assert.ok(!/data-permission-option/.test(renderPermission(turn.blocks[0])),"a resolved request has no choices");
 assert.equal(turn.activity,"Continuing…");
 for(const [status,text] of [["timed_out","No decision in time"],["stopped","nothing was approved"],["disconnected","disconnected"]])
  assert.match(permissionOutcome({...turn.blocks[0],status}),new RegExp(text));
 permissionEvent(turn,"permission","not json");
 assert.equal(turn.blocks.length,1);

 const page=renderChatView({messages:[],composer:""});
 assert.ok(!/UI preview|chat-permission-preview/.test(page),"no preview card is rendered");
 assert.ok(!/data-permission-option/.test(page),"an empty chat carries no dispatchable choice");
 const working=renderMessage({author:"Codex",body:""},{agent:"CODEX",activity:"Reading files",blocks:[]});
 assert.equal((working.match(/class="wing wing-/g)||[]).length,4,"the activity mark has four wings");
 assert.match(working,/Exploring…/);
 assert.ok(!/chat-native-activity waiting/.test(working));
 const waiting=renderMessage({author:"Codex",body:""},{agent:"CODEX",activity:"Waiting for your approval",blocks:[]});
 assert.match(waiting,/chat-native-activity waiting/);
 assert.match(waiting,/Waiting for your approval/);
 console.log("chat permission ok");
}finally{
 await rm(dir,{recursive:true,force:true});
}
