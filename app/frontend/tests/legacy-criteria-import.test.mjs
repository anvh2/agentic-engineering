// Legacy fields must reach the Go decoder before generated models discard them.
import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";
const dir=await mkdtemp(join(tmpdir(),"legacy-criteria-"));
try {
 const root=join(dirname(fileURLToPath(import.meta.url)),"..");
 const outfile=join(dir,"work-board.mjs");
 await build({entryPoints:[join(root,"src/services/work-board.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 let imported;
 globalThis.window={go:{cmd:{IssueRuntime:{ImportWorkingIssues:async issues=>{imported=issues;return []}}}},alert:message=>assert.fail(message)};
 const legacy={id:"old",description:"説明",criteria:"- 界 🌍\n  exact text\n",status:"todo",priority:"high"};
 globalThis.localStorage={getItem:()=>JSON.stringify([legacy])};
 const {loadBoard}=await import(pathToFileURL(outfile).href);
 await loadBoard(true);
 assert.equal(imported[0].criteria,legacy.criteria);
 assert.equal(imported[0].description,legacy.description);
 assert.equal(imported[0].status,"TODO");
 assert.equal(imported[0].priority,"HIGH");
} finally {await rm(dir,{recursive:true,force:true})}
