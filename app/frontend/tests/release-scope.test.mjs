// M1 Early Access exposure: gated controls become "Coming soon" without losing
// stored values or a way back to the default. Run from app/frontend: node tests/release-scope.test.mjs
import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"release-scope-"));
try{
 globalThis.window={};
 const outfile=join(dir,"settings.mjs");
 await build({entryPoints:[join(root,"src/pages/settings.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const {renderSettings}=await import(pathToFileURL(outfile).href);
 const render=settings=>renderSettings({state:{settings:{budgetCents:0,budgetEnforcement:"WARN",currency:"USD",nativeProfile:"NATIVE",knowledgeLoading:"MANIFEST_FIRST",...settings}}});

 // Defaults: the two advanced choices are not offered, and say so.
 const html=render({});
 assert.doesNotMatch(html,/id="native-profile"/);
 assert.doesNotMatch(html,/id="knowledge-loading"/);
 assert.match(html,/Lean profile · Coming soon/);
 assert.match(html,/Full bootstrap · Coming soon/);

 // A stored non-default value keeps its control, so it can be set back.
 const lean=render({nativeProfile:"LEAN"});
 assert.match(lean,/id="native-profile"/);
 assert.match(lean,/<option value="LEAN" selected>/);
 const full=render({knowledgeLoading:"FULL_BOOTSTRAP"});
 assert.match(full,/id="knowledge-loading"/);
 assert.match(full,/<option value="FULL_BOOTSTRAP" selected>/);

 // The budget stays a recommendation: shown, never applied.
 assert.match(html,/data-budget-suggestion/);
 assert.match(html,/value="0\.00"/,"the input still shows the stored budget");
 assert.doesNotMatch(render({budgetCents:500}),/data-budget-suggestion/);
}finally{await rm(dir,{recursive:true,force:true});}
