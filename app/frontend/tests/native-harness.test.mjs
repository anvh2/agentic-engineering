import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"native-harness-"));
try{
 const outfile=join(dir,"native-harness.mjs");
 await build({entryPoints:[join(root,"src/services/native-harness.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const {renderNativeHarness,draftFrom,draftChanged,leversFor,antraSessionState}=await import(pathToFileURL(outfile).href);

 const lever=(id,applied)=>({id,label:id.toUpperCase(),native:"native does X",antra:"antra does Y",mechanism:"flag "+id,reason:"because "+id,impact:"impact "+id,limitation:"limit "+id,applied});
 const ids=["auto-memory","claude-ai-connectors","skill-listing","native-subagents","host-only-tools"];
 const claude=(mode,applied)=>({kind:"CLAUDE",label:"Claude Code",mode,selectable:true,levers:ids.map(id=>lever(id,applied.includes(id))),fixed:[{label:"Sandbox",detail:"--settings sandbox",reason:"safety",scope:"Working"}],effective:{isolation:"STRICT/1"},fingerprint:"NATIVE+isolation:STRICT/1"});
 const codex={kind:"CODEX",label:"Codex CLI",mode:"NATIVE_DEFAULTS",selectable:false,levers:[],fixed:[{label:"Workspace-write sandbox",detail:"--sandbox workspace-write",reason:"safety",scope:"Working"}],effective:{},fingerprint:"NATIVE",note:"Codex has no context settings Antra narrows."};

 // Not loaded yet: say so instead of showing a guess.
 let html=renderNativeHarness(null,{mode:"OPTIMIZED",levers:[]},"","");
 assert.match(html,/data-native-harness-loading/);
 assert.doesNotMatch(html,/data-lever=/);

 // Optimized shows every lever applied but read-only; nothing to save.
 const optimized=claude("OPTIMIZED",ids);
 html=renderNativeHarness({CLAUDE:optimized,CODEX:codex},draftFrom(optimized),"","");
 for(const id of ids)assert.match(html,new RegExp(`data-lever="${id}"`));
 assert.equal([...html.matchAll(/data-isolation-lever value="[^"]+" checked disabled/g)].length,5,"Optimized applies every lever and does not let you tick them");
 assert.match(html,/data-save-isolation disabled/);
 assert.match(html,/because auto-memory/,"each lever shows its reason");
 assert.match(html,/impact host-only-tools/,"each lever shows its impact");
 assert.match(html,/limit native-subagents/,"each lever shows its limitation");
 assert.match(html,/Applies to sessions started after you save/);
 assert.match(html,/never options/);
 assert.match(html,/Effective launch of the next Claude Code session/);
 assert.match(html,/Codex has no context settings/);
 assert.match(html,/Workspace-write sandbox/);

 // Switching to Custom enables the boxes and a change becomes saveable.
 let draft={mode:"CUSTOM",levers:["native-subagents"]};
 html=renderNativeHarness({CLAUDE:optimized,CODEX:codex},draft,"","");
 assert.equal([...html.matchAll(/data-isolation-lever value="[^"]+" checked>/g)].length,1);
 assert.doesNotMatch(html,/data-isolation-lever value="auto-memory"[^>]*disabled/);
 assert.doesNotMatch(html,/data-save-isolation disabled/);
 assert.ok(draftChanged(optimized,draft));
 assert.ok(!draftChanged(optimized,{mode:"OPTIMIZED",levers:[]}));
 assert.deepEqual(leversFor("NATIVE_DEFAULTS",optimized.levers,["x"]),[]);
 assert.equal(leversFor("OPTIMIZED",optimized.levers,[]).length,5);

 // Custom with the same applied set as saved is not a change, in any order.
 const custom=claude("CUSTOM",["native-subagents","auto-memory"]);
 assert.ok(!draftChanged(custom,{mode:"CUSTOM",levers:["auto-memory","native-subagents"]}));
 assert.ok(draftChanged(custom,{mode:"CUSTOM",levers:["auto-memory"]}));

 // Native defaults: nothing applied.
 const native=claude("NATIVE_DEFAULTS",[]);
 html=renderNativeHarness({CLAUDE:native},draftFrom(native),"","");
 assert.equal([...html.matchAll(/data-isolation-lever value="[^"]+" checked/g)].length,0);

 // Errors and status are announced, and hostile text is escaped.
 html=renderNativeHarness({CLAUDE:optimized},draftFrom(optimized),"Saved.","Not saved. <b>bad</b>");
 assert.match(html,/Saved\./);
 assert.match(html,/role="alert" data-isolation-error>Not saved\. &lt;b&gt;bad&lt;\/b&gt;/);
 const hostile=claude("OPTIMIZED",ids);hostile.levers[0].reason='<img src=x onerror=alert(1)>';
 html=renderNativeHarness({CLAUDE:hostile},draftFrom(hostile),"","");
 assert.doesNotMatch(html,/<img src=x/);
 // The exclusion policy is shown with what each choice does.
 html=renderNativeHarness({CLAUDE:{...optimized,requireExclusions:false}},draftFrom(optimized),"","");
 assert.match(html,/data-exclusion-policy>/);
 assert.match(html,/Off \(default\)/);
 assert.match(html,/not applied/);
 html=renderNativeHarness({CLAUDE:{...optimized,requireExclusions:true}},draftFrom(optimized),"","");
 assert.match(html,/data-exclusion-policy checked>/);
 assert.match(html,/is refused until you remove/);
 assert.match(html,/never changes permissions, the sandbox/);
 assert.match(html,/data-inline-knowledge>/,"inline chat knowledge is off by default");
 assert.match(html,/Which documents the agent actually read is recorded/);
 html=renderNativeHarness({CLAUDE:{...optimized,inlineChatKnowledge:true}},draftFrom(optimized),"","");
 assert.match(html,/data-inline-knowledge checked>/);
 assert.match(html,/costs input tokens in every new chat session/);

 // A discovered server is not the same as an effective one.
 const connector={source:"Account connector"},own={source:"Project"};
 assert.equal(antraSessionState(connector,"CLAUDE",{CLAUDE:optimized}),"Excluded in Antra sessions (Account connectors lever)");
 assert.equal(antraSessionState(connector,"CLAUDE",{CLAUDE:native}),"Available in Antra sessions");
 assert.equal(antraSessionState(connector,"CLAUDE",null),"Not checked","an unread configuration is not guessed");
 assert.equal(antraSessionState(own,"CLAUDE",{CLAUDE:optimized}),"Inherited from the native harness","only account connectors are narrowed");
 assert.equal(antraSessionState(connector,"CODEX",{CLAUDE:optimized}),"Inherited from the native harness");
 console.log("native-harness ok");
}finally{
 await rm(dir,{recursive:true,force:true});
}
