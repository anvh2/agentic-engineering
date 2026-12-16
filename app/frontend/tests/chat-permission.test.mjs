import assert from "node:assert/strict";
import {mkdtemp,rm,writeFile} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"chat-permission-"));
try{
 const entry=join(dir,"entry.ts");
 await writeFile(entry,`export {applyPermissionEvent,answerPermission} from ${JSON.stringify(join(root,"src/services/harness-console.ts"))};\nexport {renderPermission} from ${JSON.stringify(join(root,"src/components/chat-view.ts"))};\n`);
 const outfile=join(dir,"chat-permission.mjs");
 await build({entryPoints:[entry],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const {applyPermissionEvent,answerPermission,renderPermission}=await import(pathToFileURL(outfile).href);

 const blocks=[];
 assert.equal(applyPermissionEvent(blocks,"not json"),false);
 assert.equal(applyPermissionEvent(blocks,JSON.stringify({title:"Edit files"})),false,"a card without id and state is ignored");
 assert.equal(applyPermissionEvent(blocks,JSON.stringify({id:"7",title:"Edit files",kind:"edit",paths:["/repo/README.md",3],state:"pending"})),true);
 assert.deepEqual(blocks,[{kind:"permission",id:"7",title:"Edit files",toolKind:"edit",paths:["/repo/README.md"],state:"pending",reason:undefined}]);
 const pending=renderPermission(blocks[0],"CODEX");
 assert.match(pending,/Approval needed/);
 assert.match(pending,/README\.md/);
 assert.match(pending,/data-permission-answer="allow" data-permission-agent="CODEX" data-permission-id="7">Allow once</);
 assert.match(pending,/data-permission-answer="reject"/);
 assert.doesNotMatch(pending,/always|session/i,"Chat offers no standing permission");
 assert.doesNotMatch(renderPermission(blocks[0]),/<button/,"a stored transcript has no live buttons");

 assert.equal(applyPermissionEvent(blocks,JSON.stringify({id:"7",title:"Edit files",kind:"edit",paths:["/repo/README.md"],state:"allowed",reason:"answered by the Director"})),true);
 assert.equal(blocks.length,1,"the answer updates the card in place");
 const answered=renderPermission(blocks[0],"CODEX");
 assert.doesNotMatch(answered,/<button/);
 assert.match(answered,/Allowed once/);
 applyPermissionEvent(blocks,JSON.stringify({id:"8",title:"<script>",paths:[],state:"refused"}));
 const refused=renderPermission(blocks[1],"CODEX");
 assert.match(refused,/&lt;script&gt;/);
 assert.match(refused,/Refused/);

 const calls=[];
 globalThis.window={go:{cmd:{HarnessConsole:{AnswerPermission:async(...args)=>{calls.push(args)}}}}};
 await answerPermission("CODEX","7",true);
 await answerPermission("CLAUDE","9",false);
 assert.deepEqual(calls,[["CODEX","7",true],["CLAUDE","9",false]]);
}finally{await rm(dir,{recursive:true,force:true})}
