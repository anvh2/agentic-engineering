// Render the real desktop frontend with synthetic Wails bindings. Unlike
// jsdom this checks the CSS cascade, panel bounds and hit testing in Chrome.
import assert from "node:assert/strict";
import {test} from "node:test";
import {spawn,spawnSync} from "node:child_process";
import {mkdtemp,readFile,rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join} from "node:path";
import {createServer} from "vite";
import {defaultBackend} from "./harness/app-harness.mjs";

const chrome=[process.env.CHROME_BIN,"google-chrome","chromium","chromium-browser",
 "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"].filter(Boolean)
 .find(path=>spawnSync(path,["--version"],{stdio:"ignore"}).status===0);
const delay=ms=>new Promise(resolve=>setTimeout(resolve,ms));
async function eventually(fn,label){
 for(let i=0;i<200;i++){
  const result=await fn().catch(()=>undefined);
  if(result)return result;
  await delay(100);
 }
 throw new Error("Timed out waiting for "+label);
}
const fixture=`
const defaultBackend=${defaultBackend.toString()};
const repo={id:5,name:"agentic-engineering",local_path:"/synthetic/repository"};
const run={issue_id:41,issue_key:"ANT-41",project_id:1,title:"Review workspace",phase:"IMPLEMENTING",active:true,attempt:1,metadata:{},metrics:{current:{},historical:{}},assignee:{id:7,name:"Emma"},reviewer:{id:8,name:"Rex"},repositories:[{name:repo.name,path:repo.local_path,assignee_dir:repo.local_path+"/.worktrees/ANT-41",checkout:{repository_id:5,base:"abc123",snapshot_commit:"def456",files:[]}}],runs:[],commands:[],updated_at:"2026-12-25T10:00:00Z"};
const backend=defaultBackend({IssueRuntime:{
 ListProjects:async()=>[{id:1,name:"Antra",key:"ANT",metadata:{},repositories:[repo]},{id:2,name:"Operations",key:"OPS",metadata:{},repositories:[{id:6,name:"ops-api",local_path:"/synthetic/ops"}]}],
 ListWorkingIssues:async()=>[{id:41,key:"ANT-41",project_id:1,title:run.title,description:"",status:"IN_PROGRESS",priority:"NO_PRIORITY",version:1,workspace_policy:"ISOLATED",commit_policy:"NO_COMMITS",assignee_id:7,reviewer_id:8}],
 ListIssueExecutions:async()=>[run],GetIssueExecution:async()=>run,IssueConversation:async()=>({messages:[],attempts:[],has_more:false}),
 ListCheckoutFiles:async()=>({path:"",entries:Array.from({length:100},(_,i)=>({name:"file-"+i+".go",path:"file-"+i+".go",directory:false,size:40})),truncated:false}),
 CheckoutGitStatus:async()=>({branch:"main",head:"abc123",detached:false,files:[{path:"file-1.go",original:"",status:"MODIFIED",unstaged:true}],hidden:0,truncated:false}),
},HarnessConsole:{
 ChatConversations:async k=>[{id:99,agent_id:k.agent_id,project_id:k.project_id,title:"Implement project context management and isolate repository state",archived:false,messages:40}],
 ChatHistory:async()=>({conversation_id:99,repository_dir:repo.local_path,messages:Array.from({length:40},(_,i)=>({sender_type:"AGENT",sender:"Emma",content:"Message "+i+" describing the workspace. ".repeat(15),created_at:"2026-12-25T10:00:00Z"}))})
}});
window.go=backend.go;
window.runtime={EventsOnMultiple:()=>()=>{},EventsOn:()=>()=>{},EventsOff(){},EventsEmit(){},BrowserOpenURL(){},LogError(){},LogInfo(){}};
`;
test("Workspace panels keep navigation and composer inside the viewport",{timeout:90000,skip:!chrome&&process.env.GITHUB_ACTIONS!=="true"?"Chrome executable unavailable":false},async()=>{
 assert.ok(chrome,"GitHub Actions must provide Chrome for the visual layout regression");
 const profile=await mkdtemp(join(tmpdir(),"antra-workspace-layout-"));
 let server,child,socket;
 try{
  // A dependency that Vite finds late rebuilds its cache and reloads the page,
  // which without HMR never hears of it. So the one its scan misses is named,
  // and the cache is not shared with the other layout test.
  server=await createServer({configFile:false,cacheDir:join(profile,"vite"),optimizeDeps:{include:["react/jsx-dev-runtime"]},server:{host:"127.0.0.1",port:0,hmr:false},plugins:[{name:"workspace-layout-fixture",configureServer(vite){
   vite.middlewares.use("/__workspace_layout_test",async(_req,res)=>{
    const entry=await readFile(new URL("../index.html",import.meta.url),"utf8");
    const html=await vite.transformIndexHtml("/__workspace_layout_test",entry.replace('<script type="module"','<script>'+fixture+'</script><script type="module"'));
    res.setHeader("Content-Type","text/html");res.end(html);
   });
  }}]});
  await server.listen();
  const port=server.httpServer.address().port;
  child=spawn(chrome,["--headless=new","--no-sandbox","--disable-dev-shm-usage","--disable-gpu","--no-first-run","--remote-debugging-port=0","--user-data-dir="+profile,"about:blank"],{stdio:"ignore"});
  const debugPort=await eventually(async()=> (await readFile(join(profile,"DevToolsActivePort"),"utf8")).split("\n")[0],"Chrome DevTools");
  const page=await eventually(async()=> (await (await fetch("http://127.0.0.1:"+debugPort+"/json/list")).json()).find(p=>p.type==="page"),"browser page");
  socket=new WebSocket(page.webSocketDebuggerUrl);
  await new Promise((resolve,reject)=>{socket.addEventListener("open",resolve,{once:true});socket.addEventListener("error",reject,{once:true})});
  let id=0;const pending=new Map();
  socket.addEventListener("message",event=>{
   const data=JSON.parse(event.data),request=pending.get(data.id);
   if(request){pending.delete(data.id);data.error?request.reject(Error(data.error.message)):request.resolve(data.result)}
  });
  const send=(method,params={})=>new Promise((resolve,reject)=>{const key=++id;pending.set(key,{resolve,reject});socket.send(JSON.stringify({id:key,method,params}))});
  const evaluate=async expression=>{
   const response=await send("Runtime.evaluate",{expression,returnByValue:true,awaitPromise:true});
   if(response.exceptionDetails)throw Error(response.exceptionDetails.text);
   return response.result.value;
  };
  await send("Page.enable");
  await send("Emulation.setDeviceMetricsOverride",{width:1280,height:900,deviceScaleFactor:1,mobile:false});
  await send("Page.navigate",{url:"http://127.0.0.1:"+port+"/__workspace_layout_test"});
  await eventually(()=>evaluate('!!document.querySelector(".app-rail [data-page=Workspace]")'),"desktop shell");
  await evaluate('document.querySelector(".app-rail [data-page=Workspace]").click()');
  await eventually(()=>evaluate(`!!document.querySelector(".ws-tree-row") && !!document.querySelector('[aria-label="Select worktree ANT-41"]')`),"repository tree and worktrees").catch(async e=>{console.log(await evaluate("document.body.innerText.slice(0,3000)"));throw e});
  await evaluate(`document.querySelector('[aria-label="Toggle agent chat"]').click()`);
  await eventually(()=>evaluate('document.querySelector(".ws-chat-host .chat-transcript")?.textContent.includes("Message 39")'),"long conversation").catch(async e=>{console.log(await evaluate("document.body.innerText.slice(-3000)"));throw e});
  const measure=`(()=>{
   const q=s=>document.querySelector(s),body=q(".ws-body"),left=q(".ws-left"),right=q(".ws-right"),tree=q(".ws-sidebar-content"),transcript=q(".ws-chat-host .chat-transcript");
   const box=e=>e.getBoundingClientRect();
   const within=(element,parent)=>{const a=box(element),b=box(parent);return a.height>0&&a.width>0&&a.y>=b.y-1&&a.bottom<=b.bottom+1};
   const clickable=el=>{const r=box(el);return el.contains(document.elementFromPoint(r.x+r.width/2,r.y+r.height/2))};
   const controls=[q(".ws-side-tabs"),q("[aria-label='Select current checkout']"),q("[aria-label='Select worktree ANT-41']")];
   const composer=q(".ws-chat-host .chat-bottom"),prompt=q("#workspace-chat-prompt"),agent=q("[aria-label='Chat agent']");
   const header=q(".ws-chat-host .chat-header"),avatar=header.querySelector(".group-header-avatar"),title=header.querySelector(".chat-header-title"),actions=header.querySelector(".chat-header-actions");
   const centered=(a,b)=>Math.abs(box(a).y+box(a).height/2-box(b).y-box(b).height/2)<=2;
   const headerCompact=box(header).height<=44&&box(avatar).height<=24&&box(title).width>0&&centered(avatar,title)&&centered(title,actions)&&box(title).right<=box(actions).x+1&&[...actions.children].every(clickable);
   const inputRow=prompt.parentElement;
   const composerCompact=box(composer).height<=90&&box(agent).height<=26&&box(inputRow).height<=34&&[...inputRow.querySelectorAll("button")].every(clickable);
   return {left:within(left,body),right:within(right,body),controls:controls.map(e=>within(e,left)&&clickable(e)),treeScroll:q(".ws-repositories")?q(".ws-repositories").scrollHeight>q(".ws-repositories").clientHeight:true,transcriptScroll:transcript.scrollHeight>transcript.clientHeight,composer:within(composer,right)&&within(prompt,composer)&&within(agent,composer)&&clickable(prompt)&&clickable(agent),title:within(header,right),headerCompact,composerCompact};
  })()`;
  for(const [width,height] of [[1440,900],[1280,720],[1024,600]]){
   await send("Emulation.setDeviceMetricsOverride",{width,height,deviceScaleFactor:1,mobile:false});
   await evaluate("new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)))");
   const m=await evaluate(measure);
   assert.ok(m.left&&m.right&&m.controls.every(Boolean)&&m.treeScroll&&m.transcriptScroll&&m.composer&&m.title&&m.headerCompact&&m.composerCompact,JSON.stringify({width,height,...m}));
   console.log("Workspace",width+"x"+height,JSON.stringify(m));
  }
  await evaluate(`document.querySelector('[aria-label="Review diff: agentic-engineering"]').click()`);
  await eventually(()=>evaluate('!!document.querySelector(".ws-changes")'),"Changes view");
  await evaluate('document.querySelector("[role=tab][aria-label=Files]").click()');
  await eventually(()=>evaluate('!!document.querySelector(".ws-tree-row")'),"back to Files");
 }finally{
  socket?.close();if(child&&child.exitCode===null){child.kill();await Promise.race([new Promise(r=>child.once("exit",r)),delay(2000)])}
  await server?.close();await rm(profile,{recursive:true,force:true,maxRetries:3});
 }
});
