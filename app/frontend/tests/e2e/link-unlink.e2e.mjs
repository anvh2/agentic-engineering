// UI to backend: link a workspace folder holding several repositories, then
// unlink one, through the real controller and the real Go handlers.
import assert from "node:assert/strict";
import {test,after} from "node:test";
import {mkdtemp,mkdir,writeFile,symlink,rm,realpath} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join} from "node:path";
import {execFileSync} from "node:child_process";
import {boot,cleanup,settle} from "../harness/app-harness.mjs";
import {startGoBackend,realBackend} from "./go-bridge.mjs";

const git=(cwd,...args)=>execFileSync("git",["-c","user.name=T","-c","user.email=t@l",...args],{cwd,stdio:"pipe"});
async function repo(path,withCommit=true){
 await mkdir(path,{recursive:true});
 git(path,"init","-q");
 await writeFile(join(path,"README.md"),"x\n");
 if(withCommit){git(path,"add","-A");git(path,"commit","-qm","c");}
}

const workspace=await realpath(await mkdtemp(join(tmpdir(),"antra-ws-")));
const outside=await realpath(await mkdtemp(join(tmpdir(),"antra-out-")));
await repo(join(workspace,"api"));
await repo(join(workspace,"web"));
await repo(join(workspace,"libs","shared"));            // nested one level down
await repo(join(workspace,"api","vendor-tool"));         // a repository inside another
await repo(join(outside,"elsewhere"));                   // reached through a symlink
await symlink(join(outside,"elsewhere"),join(workspace,"linked"));
await mkdir(join(workspace,"broken"));                   // a checkout whose .git is damaged
await writeFile(join(workspace,"broken",".git"),"gitdir: /nonexistent/place\n");

const go=await startGoBackend();
after(async()=>{await go.stop();await cleanup();await rm(workspace,{recursive:true,force:true});await rm(outside,{recursive:true,force:true});});

const text=app=>app.doc.body.textContent.replace(/\s+/g," ");
const reposOf=async()=>(await go.call("IssueRuntime","ListProjects",[]))[0]?.repositories?.map(r=>r.local_path).sort()??[];

test("link a workspace folder with several repositories, then unlink one", async()=>{
 const answers={pick:workspace};
 const {backend,confirms,notices}=realBackend(go,answers);
 await go.call("IssueRuntime","SaveProject",[{id:0,name:"Demo",description:"",key:"DEMO",delivery_policy:"KEEP_ISOLATED",metadata:{},repositories:[]}]);
 const app=await boot(backend);
 await app.click('[data-page="Projects"]');
 // Each project is a card whose "Project settings" button opens it.
 const row=[...app.doc.querySelectorAll("[data-project-row]")].find(card=>/Demo/.test(card.querySelector("h2")?.textContent??""));
 assert.ok(row,"project row");
 row.querySelector("[data-project]").dispatchEvent(new app.w.MouseEvent("click",{bubbles:true}));await settle(40);
 await app.click('[data-project-setting-tab="Repositories"]');
 await app.click("[data-project-add-folder]");
 await settle(200);
 const stored=await reposOf();
 assert.equal(stored.length,5,"api, api/vendor-tool, libs/shared, linked (symlink) and web are linked");
 assert.ok(notices.some(n=>/broken/.test(n)&&/not a usable repository/.test(n)),"the broken checkout is named, not silently dropped");

 const click=async el=>{el.dispatchEvent(new app.w.MouseEvent("click",{bubbles:true}));await settle(120);};
 const unlinkOf=name=>[...app.doc.querySelectorAll("[data-unlink]")].find(b=>b.parentElement?.parentElement?.textContent.includes("/"+name));

 // Every linked repository, including those found through the folder, has an Unlink control.
 assert.equal(app.doc.querySelectorAll("[data-unlink]").length,5,"each repository found through the folder can be unlinked");
 const exists=async name=>{try{execFileSync("git",["-C",join(workspace,name),"rev-parse","--git-dir"],{stdio:"pipe"});return true;}catch{return false;}};

 // Unlink one repository: it leaves the project, the others stay, the disk is untouched.
 await click(unlinkOf("web"));
 let left=await reposOf();
 assert.equal(left.length,4);
 assert.ok(!left.some(p=>p.endsWith("/web")),"web is no longer linked");
 assert.ok(await exists("web"),"unlinking never deletes the repository on disk");
 assert.ok(!text(app).includes(join(workspace,"web")+" "),"the page no longer lists it");
 assert.ok(left.some(p=>p.endsWith("/api")),"the others stay linked");

 // Rescan says it links the folder's repositories again, and it does.
 await click(app.doc.querySelector("[data-project-rescan]"));
 // The rescan makes several real bridge calls; wait for it instead of a fixed number of ticks.
 for(let i=0;i<50&&(await reposOf()).length<5;i++)await new Promise(r=>setTimeout(r,100));
 assert.equal((await reposOf()).length,5,"a rescan links web again");

 // Unlink folder asks first; declining changes nothing.
 answers.confirm=()=>false;
 await click(app.doc.querySelector("[data-project-unlink-folder]"));
 assert.equal((await reposOf()).length,5,"a declined confirmation unlinks nothing");
 assert.match(confirms.at(-1).message,/Unlink 5 repositories/);
 assert.match(confirms.at(-1).message,/Nothing is deleted from disk/);

 // Accepting unlinks every repository the folder brought, and only those.
 answers.confirm=()=>true;
 await click(app.doc.querySelector("[data-project-unlink-folder]"));
 assert.deepEqual(await reposOf(),[],"every repository of the folder is unlinked");
 assert.ok(await exists("api")&&await exists("web"),"nothing was deleted from disk");
 assert.equal(app.doc.querySelectorAll("[data-unlink]").length,0);
 assert.ok(!text(app).includes("Rescan"),"the folder is gone from the project");
});
