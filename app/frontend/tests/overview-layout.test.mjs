// Render the real desktop frontend with synthetic Wails bindings. Unlike
// jsdom this checks the CSS cascade, grid tracks and text geometry in Chrome.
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
const base={project_id:1,description:"",priority:"HIGH",version:1,workspace_policy:"ISOLATED",commit_policy:"NO_COMMITS",assignee_id:7,reviewer_id:8};
const issue={...base,id:41,key:"ANT-41",title:"Validate the desktop workflow",status:"IN_PROGRESS"};
const repo={id:5,name:"agentic-engineering-with-a-long-repository-name",local_path:"/synthetic/repository"};
const execution={issue_id:41,issue_key:issue.key,project_id:1,title:issue.title,phase:"IMPLEMENTING",active:true,attempt:1,metadata:{},metrics:{current:{},historical:{}},assignee:{id:7,name:"Emma"},reviewer:{id:8,name:"Rex"},repositories:[],runs:[],commands:[],updated_at:"2026-12-24T10:00:00Z"};
const backend=defaultBackend({IssueRuntime:{
 ListProjects:async()=>[{id:1,name:"Antra",key:"ANT",metadata:{},repositories:[repo]},{id:2,name:"Empty workspace",key:"NEW",metadata:{},repositories:[]},{id:3,name:"Queued workspace",key:"QUE",metadata:{},repositories:[]}],
 ListWorkingIssues:async()=>[issue,{...base,id:42,key:"ANT-42",title:"Review terminal lifecycle",status:"IN_REVIEW"},{...base,id:43,key:"ANT-43",title:"Plan repository index",status:"TODO"},{...base,id:44,project_id:3,key:"QUE-44",title:"Queued workspace task",status:"TODO"}],
 ListIssueExecutions:async()=>[execution],GetIssueExecution:async()=>execution,IssueConversation:async()=>({messages:[],attempts:[],has_more:false}),
},HarnessConsole:{ChatConversations:async k=>k.agent_id===7?[{id:19,title:"Review the workspace repository index and plan the next engineering milestone",archived:false,messages:2,updated_at:"2026-12-24T10:00:00Z"}]:[]}});
window.go=backend.go;
window.runtime={EventsOnMultiple:()=>()=>{},EventsOn:()=>()=>{},EventsOff(){},EventsEmit(){},BrowserOpenURL(){},LogError(){},LogInfo(){}};
`;
test("Overview browser layout at desktop widths",{timeout:90000,skip:!chrome&&process.env.GITHUB_ACTIONS!=="true"?"Chrome executable unavailable":false},async()=>{
 assert.ok(chrome,"GitHub Actions must provide Chrome for the visual layout regression");
 const profile=await mkdtemp(join(tmpdir(),"antra-overview-layout-"));
 let server,child,socket;
 try{
  // A dependency that Vite finds late rebuilds its cache and reloads the page,
  // which without HMR never hears of it. So the one its scan misses is named,
  // and the cache is not shared with the other layout test.
  server=await createServer({configFile:false,cacheDir:join(profile,"vite"),optimizeDeps:{include:["react/jsx-dev-runtime"]},server:{host:"127.0.0.1",port:0,hmr:false},plugins:[{name:"overview-layout-fixture",configureServer(vite){
   vite.middlewares.use("/__overview_layout_test",async(_req,res)=>{
    const entry=await readFile(new URL("../index.html",import.meta.url),"utf8");
    const html=await vite.transformIndexHtml("/__overview_layout_test",entry.replace('<script type="module"','<script>'+fixture+'</script><script type="module"'));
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
  await send("Page.navigate",{url:"http://127.0.0.1:"+port+"/__overview_layout_test"});
  await eventually(()=>evaluate('!!document.querySelector(".ov-resume [data-overview-conversation]") && !!document.querySelector(".ov-resume [data-overview-workspace]") && document.querySelector(".ov-main").textContent.includes("Validate the desktop workflow")'),"populated Overview");
  const measure=`(()=>{
   const q=s=>document.querySelector(s),box=e=>{const r=e.getBoundingClientRect();return {x:r.x,y:r.y,w:r.width,h:r.height,right:r.right,bottom:r.bottom}};
   const grid=q(".ov-grid"),left=q(".ov-main"),right=q(".ov-aside"),row=q("[data-overview-conversation] .ov-row-text strong");
   const s=getComputedStyle(right),label=getComputedStyle(row),header=q(".ov-heading");
   return {grid:box(grid),left:box(left),right:box(right),header:box(header),actions:box(q(".ov-quick")),
    columns:getComputedStyle(grid).gridTemplateColumns,position:s.position,background:s.backgroundColor,
    nested:!!q(".overview-command main,.overview-command aside"),label:{width:box(row).w,height:box(row).h,lineHeight:parseFloat(label.lineHeight),whiteSpace:label.whiteSpace,clamp:label.webkitLineClamp},
    overflow:[q(".overview-command"),grid,left,right,...right.querySelectorAll(".ov-resume")].some(e=>e.scrollWidth>e.clientWidth+2)};
  })()`;
  for(const width of [1280,1440,1920,2560,960]){
   await send("Emulation.setDeviceMetricsOverride",{width,height:900,deviceScaleFactor:1,mobile:false});
   await evaluate("new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)))");
   const m=await evaluate(measure);
   assert.equal(m.nested,false);assert.equal(m.position,"static");assert.equal(m.background,"rgba(0, 0, 0, 0)");
   assert.ok(Math.abs(m.header.x-m.grid.x)<=1 && Math.abs(m.header.right-m.grid.right)<=1,"header and grid align");
   assert.equal(m.overflow,false,"no horizontal overflow at "+width);
   if(m.grid.w>809){
    assert.ok(m.right.w>=280&&m.right.w/m.grid.w>=.32,"right column keeps useful space at "+width);
    assert.ok(Math.abs(m.left.y-m.right.y)<=1&&m.right.x>m.left.right,"two aligned columns");
    assert.ok(Math.abs(m.right.right-m.grid.right)<=1,"right column reaches grid edge");
    assert.ok(m.label.width>=180,"conversation title has enough readable space");
   }else{
    assert.ok(m.right.y>=m.left.bottom&&Math.abs(m.left.w-m.right.w)<=1,"narrow content stacks without compressing the right column");
   }
   assert.equal(m.label.whiteSpace,"normal");assert.equal(m.label.clamp,"2");
   assert.ok(m.label.height>=m.label.lineHeight-1&&m.label.height<=m.label.lineHeight*2+1,"conversation label is limited to two readable lines");
   console.log("Overview",width+"px",JSON.stringify({grid:Math.round(m.grid.w),left:Math.round(m.left.w),right:Math.round(m.right.w),columns:m.columns,label:Math.round(m.label.width)}));
  }
  await send("Emulation.setDeviceMetricsOverride",{width:1280,height:900,deviceScaleFactor:1,mobile:false});
  await evaluate(`document.querySelector('[data-switch-project="3"]').click()`);
  await eventually(()=>evaluate(`!!document.querySelector('[data-overview-empty-section="attention"]') && !!document.querySelector('[data-overview-empty-section="executions"]') && document.querySelector(".ov-main").textContent.includes("Queued workspace task")`),"partial empty Overview");
  const partial=await evaluate(`[...document.querySelectorAll(".ov-main .ov-section-empty")].map(e=>({kind:e.dataset.overviewEmptySection,height:e.getBoundingClientRect().height,overflow:e.scrollWidth>e.clientWidth+2}))`);
  assert.deepEqual(partial.map(x=>x.kind),["attention","executions"]);
  assert.ok(partial.every(x=>x.height>=70&&!x.overflow),"empty sections stay readable next to real queued work");
  console.log("Overview partial empty",JSON.stringify(partial));
  await evaluate(`document.querySelector('[data-switch-project="2"]').click()`);
  await eventually(()=>evaluate('!!document.querySelector(".ov-empty-state") && !!document.querySelector(".ov-resume-empty")'),"empty project Overview");
  for(const width of [1280,960]){
   await send("Emulation.setDeviceMetricsOverride",{width,height:900,deviceScaleFactor:1,mobile:false});
   await evaluate("new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)))");
   const state=await evaluate(`(()=>{
    const q=s=>document.querySelector(s),empty=q(".ov-empty-state"),grid=q(".ov-grid"),right=q(".ov-aside"),cta=empty.querySelector("button");
    const r=empty.getBoundingClientRect(),b=cta.getBoundingClientRect(),g=grid.getBoundingClientRect();
    return {width:r.width,height:r.height,ctaInside:b.x>=r.x&&b.right<=r.right&&b.y>=r.y&&b.bottom<=r.bottom,
     fits:r.x>=g.x-1&&r.right<=g.right+1,overflow:[empty,grid,right].some(e=>e.scrollWidth>e.clientWidth+2),
     title:empty.querySelector("h2").textContent,quick:q(".ov-quick").querySelectorAll("button").length};
   })()`);
   assert.equal(state.title,"Ready to start working?");
   assert.equal(state.quick,3);
   assert.ok(state.width>260&&state.height>=200&&state.ctaInside&&state.fits&&!state.overflow,"empty state fits and retains quick actions at "+width);
   console.log("Overview empty state",width+"px",JSON.stringify(state));
  }
 }finally{
  socket?.close();if(child&&child.exitCode===null){child.kill();await Promise.race([new Promise(r=>child.once("exit",r)),delay(2000)])}
  await server?.close();await rm(profile,{recursive:true,force:true,maxRetries:3});
 }
});
