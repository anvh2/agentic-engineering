import assert from "node:assert/strict";
import {mkdtemp,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join,dirname} from "node:path";
import {fileURLToPath,pathToFileURL} from "node:url";
import {build} from "esbuild";

const root=join(dirname(fileURLToPath(import.meta.url)),"..");
const dir=await mkdtemp(join(tmpdir(),"capability-state-"));
try{
 const outfile=join(dir,"capability-state.mjs");
 await build({entryPoints:[join(root,"src/services/capability-state.ts")],bundle:true,platform:"node",format:"esm",outfile,logLevel:"error"});
 const {mcpStateLabel,pluginStateLabel,inventoryNote}=await import(pathToFileURL(outfile).href);

 assert.equal(mcpStateLabel({enabled:"enabled",connection:"connected"}),"Connected");
 assert.equal(mcpStateLabel({enabled:"enabled",connection:"failed"}),"Connection failed");
 assert.equal(mcpStateLabel({enabled:"enabled",connection:"needs authentication"}),"Needs authentication");
 assert.equal(mcpStateLabel({enabled:"unverified",connection:"pending approval"}),"Pending approval");
 assert.equal(mcpStateLabel({enabled:"disabled",connection:"disabled"}),"Disabled");
 assert.equal(mcpStateLabel({enabled:"enabled",connection:"unverified"}),"Enabled · connection not verified","Codex lists enabled servers without health-checking them");
 assert.equal(mcpStateLabel({enabled:"unverified",connection:"unverified"}),"Not verified","a file declaration proves nothing about state");

 assert.equal(pluginStateLabel({enabled:"enabled",origin:"native"}),"Enabled");
 assert.equal(pluginStateLabel({enabled:"disabled",origin:"native"}),"Disabled");
 assert.equal(pluginStateLabel({enabled:"enabled",origin:"file"}),"Enabled (config file)","a config flag is not what the CLI reported");
 assert.equal(pluginStateLabel({enabled:"unverified",origin:"file"}),"Not verified");

 assert.match(inventoryNote(2,"servers",[{origin:"native"},{origin:"file"}]),/native CLI/);
 assert.match(inventoryNote(1,"servers",[{origin:"file"}]),/Connection status unverified/);
 assert.match(inventoryNote(3,"plugins",[{origin:"native"}]),/native CLI/);
 assert.match(inventoryNote(0,"plugins",[]),/Enabled state unverified/);
}finally{
 await rm(dir,{recursive:true,force:true});
}
