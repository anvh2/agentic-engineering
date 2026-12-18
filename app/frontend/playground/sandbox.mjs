const root=document.querySelector("#root");
const esc=s=>String(s??"").replace(/[&<>"']/g,c=>({"&":"&amp;","<":"&lt;",">":"&gt;",'"':"&quot;","'":"&#39;"}[c]));
const icon=name=>'<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">'+(icons[name]||icons.Work)+'</svg>';
const btn=(act,label,cls="",extra="")=>'<button type="button" data-act="'+esc(act)+'" class="'+cls+'" '+extra+'>'+label+'</button>';
const field=(label,id,value="",multi=false)=>'<label class="pg-field">'+label+(multi?'<textarea id="'+id+'" rows="4">'+esc(value)+'</textarea>':'<input id="'+id+'" value="'+esc(value)+'">')+'</label>';
const opts=(list,selected)=>list.map(v=>'<option '+(selected===v?"selected":"")+'>'+esc(v)+'</option>').join("");
const read=id=>document.getElementById(id)?.value??"";
const team=[{username:"Andrew",role:"Engineering Lead",model:"Claude",languages:["Go"]},{username:"Mathew",role:"Backend Engineer",model:"Codex",languages:["Go","SQL"]},{username:"Linh",role:"Reviewer",model:"Claude",languages:["Go","TypeScript"]}];
const names=team.map(a=>a.username);
const face=n=>'<span class="pg-face '+({Andrew:"pg-lilac",Mathew:"pg-blue",Director:"pg-red"}[n]||"")+'">'+esc(n?.slice(0,2).toUpperCase()||"—")+'</span>';
const labels={BACKLOG:"Backlog",TODO:"To Do",IN_PROGRESS:"In Progress",IN_REVIEW:"In Review",DONE:"Done"};
const flows=["Lead","Developer","Reviewer","Director"];
let board,remotes,screen,selected,tab,provider,preview,form,demoError,hidden=false,dialog="",fault="",draft="",reviewFile=false,query="",savedText="",notice="",timer,commands=[],scenario="";
function fixture(id,title,description,status="TODO",path="internal/work/sync.go"){
 const stage={BACKLOG:0,TODO:0,IN_PROGRESS:1,IN_REVIEW:2,DONE:3}[status];
 const x={id:String(id),issueKey:"AEP-"+id,project:"1",title,description,status,stage,path,
   assignee:"Mathew",reviewer:"Linh",lead:"Andrew",repositories:["core"],history:[],attempt:1,dispatched:false,blocker:false,version:1};
 x.history.push(["Director","Created issue in "+labels[status]]);
 if(stage)x.history.push(["Mathew","Implemented a change in "+path]);
 if(stage>1)x.history.push(["Linh","Reviewed the captured revision and ran targeted checks."]);
 if(stage>2)x.history.push(["Director","Accepted the verified change."]);
 return x;
}
function seed(){
 remotes={GitHub:{reference:"example/ledger#42",identity:"github:42",title:"Retry webhook delivery safely",description:"Persist the delivery key and ignore duplicate webhook events.",status:"open",category:"TODO",priority:"NO_PRIORITY",revision:1},
 Jira:{reference:"ENG-104",identity:"jira:sample:104",title:"Validate invoice permissions",description:"Restrict access to the billing administrator. Cover denied requests.",status:"In Progress",category:"IN_PROGRESS",priority:"HIGH",revision:1,transitions:[{id:"1",target:"To Do",category:"TODO"},{id:"2",target:"In Progress",category:"IN_PROGRESS"},{id:"3",target:"Done",category:"DONE"}]}};
 board=[fixture(32,"Add a retry limit to webhook delivery","Cap retries at three attempts and preserve the original error."),
 fixture(31,"Update installation guide","Document how to open the desktop build.","TODO","docs/setup.md"),
 fixture(30,"Protect concurrent payroll updates","Validate optimistic locking during concurrent payroll updates.","IN_PROGRESS","db/migrations/034_payroll.sql"),
 fixture(29,"Prevent duplicate API requests","Keep the idempotency key stable across retries. Cover duplicates and network timeouts.","IN_REVIEW","internal/api/requests.go"),
 fixture(28,"Record review decisions","Persist the decision and the reviewed snapshot.","DONE","internal/work/review.go"),
 fixture(27,"Restore draft after reconnect","Keep unsent text when a session disconnects.","DONE","frontend/chat.ts"),
 fixture(26,"Link provider issue identities","Preserve the provider's stable identifier when the issue key changes.","BACKLOG")];
 board[2].dispatched=true;board[2].blocker=true;board[2].history.push(["Mathew","Blocked on the rollback policy. Requested a decision."]);
 board[4].delivery="Partial";board[5].delivery="Draft PR";
 selected="";screen="Working";tab="Properties";provider="";preview=null;form={title:"",description:""};demoError="";fault="";draft="";reviewFile=false;query="";dialog="";savedText="";commands=[];scenario="";
}
seed();
const item=()=>board.find(i=>i.id===selected);
function runOf(i){
 if(!i||!i.stage)return undefined;
 const reviewed=i.stage>=2&&!i.stale;
 const repo={id:"1",name:"core",path:"core",snapshotCommit:i.stale?"":"7acf9e"+i.id,patchSha256:"abcd",patch:"patch",files:[{path:i.path}]};
 return {attempt:i.attempt,cause:i.blocker?"ESCALATION":"",error:i.blocker?"Confirm the rollback policy.":"",submission:i.history.at(-1)[1],
  phase:i.blocker?"FAILED":i.stage===3?"ACCEPTED":reviewed?"IN_REVIEW":i.stopped?"STOPPED":"IMPLEMENTING",active:i.stage===1&&!i.stopped&&!i.blocker,
  approvedReview:reviewed?"Approved":"",repositories:[repo],reviews:reviewed?[{turnId:"r"}]:[],
  runs:[{turnId:"d",attempt:i.attempt,duty:"ASSIGNEE",usage:[{costKind:"REPORTED",costUsd:0.084}]},...(reviewed?[{turnId:"r",attempt:i.attempt,duty:"REVIEWER",usage:[]}]:[])],
  commands:reviewed?[{turnId:"r",command:"go test ./...",test:true,exitCode:i.failed?1:0}]:[]};
}
function toast(text){notice=text;clearTimeout(timer);timer=setTimeout(()=>{notice="";document.querySelector(".pg-toast")?.remove()},3300)}
function open(id,t="Properties"){selected=String(id);screen="Working";tab=t;dialog="";preview=null;fault="";draft="";reviewFile=false;demoError="";scenario="";}
function scene(name){screen=name;selected="";dialog="";demoError="";preview=null;scenario="";}
function modal(p){provider=p;dialog="source";preview=null;fault="";demoError="";scenario="";}
function avatar(n){return face(n)+" "+esc(n)}
const scenarios=[["01","GitHub sync","GitHub"],["02","Jira sync","Jira"],["03","Lead handoff","lead"],["04","Escalation","blocked"],["05","Review changes","review"],["06","Delivery retry","delivery"],["07","Workspace map","Workspace"],["08","Usage & cost","Usage"]];
function shell(){
 const entries={Home:"Guide",Work:"Working",Team:"Team",Chat:"Chat",Knowledge:"Workspace",Insights:"Usage",Settings:"Settings"};
 const active=Object.keys(entries).find(k=>entries[k]===screen)||"Work";
 const nav=Object.entries(entries).map(([k,v])=>btn("goto:"+v,icon(k),"rail-item "+(active===k?"active":""),'title="'+k+'" aria-label="'+k+'"')).join("");
 const side=Object.entries({Working:"Objectives",Backlog:"Backlog"}).map(([k,v])=>btn("goto:"+k,'<span class="nav-icon">'+icon(v)+'</span>'+k,"nav "+(screen===k&&!selected?"active":""))).join("");
 const bar='<div class="native-dragbar">'+btn("collapse",icon("Work"),"","aria-label=\"Toggle sidebar\"")+'<b>Antra</b><span class="pg-tag">Playground</span><span class="pg-extra">M1–M4 &nbsp; / &nbsp; Isolated demo data</span><span class="wk-spacer"></span>'+btn("goto:Guide","Guide")+btn("reset","Reset")+btn("fullscreen",document.fullscreenElement?"Exit full screen":"Full screen")+'</div>';
 return bar+'<div class="layout desktop-shell '+(hidden?"sidebar-collapsed":"")+'"><nav class="app-rail"><div class="rail-logo" title="Agentic Engineering">A</div>'+nav+'</nav><aside class="section-sidebar" '+(hidden?"hidden":"")+'><div class="section-heading">Work</div>'+side+'<div class="pg-lab">Playground</div>'+scenarios.map(([num,label,key])=>btn("demo:"+key,'<span class="pg-num">'+num+'</span>'+label,"nav "+(scenario===key?"active":""))).join("")+'<div class="sidebar-foot">Agentic Engineering<br>Mock providers · Offline</div></aside><main class="issues-page"><div class="page-content"><div id="work-root"><section class="wk-shell">'+(selected?detail(item()):["Working","Backlog"].includes(screen)?kanban():page())+(dialog?overlay():"")+'</section></div></div></main></div>'+(notice?'<div class="pg-toast" role="status">'+esc(notice)+'</div>':"");
}
function kanban(){
 const backlog=screen==="Backlog";
 const cards=s=>board.filter(i=>i.status===s);
 const header='<header class="wk-toolbar"><strong>'+screen+'</strong><span>'+board.filter(i=>(i.status==="BACKLOG")===backlog).length+'</span><div class="wk-spacer"></div><span class="pg-extra">AEP</span>'+btn("new","+ New issue")+'</header>';
 const card=i=>btn("open:"+i.id,'<div class="wk-card-top"><small>'+i.issueKey+'</small><span class="'+(i.blocker?"pg-alert":"pg-muted")+'">'+(i.blocker?"↑↑":i.stage===2?"↑":"=")+'</span></div><strong>'+esc(i.title)+'</strong><span class="wk-card-person">'+avatar(i.assignee)+'</span>'+(i.provider?'<small>'+i.provider+' · '+remotes[i.provider].reference+'</small>':"")+(i.blocker?'<small class="pg-alert">Needs a decision</small>':i.stage===1?'<small class="pg-live">'+(i.stopped?"Stopped":"Implementing")+'</small>':i.stage===2?'<small class="pg-live">Ready for review</small>':i.delivery?'<small class="'+(i.delivery==="Partial"?"pg-alert":"pg-pass")+'">'+(i.delivery==="Partial"?"1 of 2 delivered · Retry":i.delivery)+'</small>':""),"wk-card",'draggable="true" data-id="'+i.id+'"');
 return header+'<div class="wk-board">'+Object.keys(labels).filter(s=>(s==="BACKLOG")===backlog).map((s,j)=>'<section class="wk-column" data-column="'+s+'"><header><span style="color:'+["#91919b","#dcb165","#9dbdfa","#8ac7a8"][j]+'">◉</span><strong>'+labels[s]+'</strong><span>'+cards(s).length+'</span><div class="wk-spacer"></div>'+btn("new","+","","aria-label=\"New issue\"")+'</header>'+(cards(s).map(card).join("")||'<p>No issues</p>')+'</section>').join("")+'</div>';
}
function flow(i){
 return '<div class="pg-path">'+flows.map((role,j)=>{
 const done=i.stage>j||(i.stage===3&&j===3);
 return '<div>'+face([i.lead,i.assignee,i.reviewer,"Director"][j])+'<strong>'+role+'</strong><small class="'+(done?"pg-pass":i.stage===j?"pg-live":"pg-muted")+'">'+(j===0&&!i.dispatched?"Optional":done?"Complete":i.stage===j?(i.blocker?"Blocked":i.stopped?"Stopped":"Current"):"Waiting")+'</small></div>';
 }).join('<hr>')+'</div>';
}
function detail(i){
 const run=runOf(i),a=assess(i,run,1);
 const panes=["Properties","Execution","Evidence","Delivery"];
 const eventList=i.history.slice().reverse().map(([n,b])=>'<div class="pg-activity">'+face(n)+'<div><strong>'+esc(n)+'</strong><p>'+esc(b)+'</p></div></div>').join("");
 let panel="";
 if(tab==="Properties"){
  panel='<h3>Properties</h3>'+[["Status",labels[i.status]],["Assignee",i.assignee],["Reviewer",i.reviewer],["Workspace","Isolated worktrees"],["Budget","$3.00 · Warn"]].map(([k,v])=>'<div class="wk-property"><span>'+k+'</span><span>'+esc(v)+'</span></div>').join("")+
  (i.provider?'<div class="wk-sync-linked">'+btn("compare","Compare "+remotes[i.provider].reference,"pg-plain pg-wide")+'</div>':"")+
  '<details class="wk-handoff" open><summary>Plan &amp; handoff · '+a.risk+'</summary><div><strong>'+a.reason+'</strong><p>'+a.plan+'</p><p>'+a.tests+' tests this attempt · '+a.evidence+'</p><label>Consult an agent as Lead<select id="lead">'+opts(names,i.lead)+'</select></label><textarea id="decision" rows="3" placeholder="What decision do you need?"></textarea>'+btn("draft","Open draft in Chat")+'<small>Only Send starts a turn.</small></div></details>'+
  (i.stage===0?'<div class="pg-actions">'+btn("direct","Assign directly","wk-primary")+'</div>':"");
 }else if(tab==="Execution"){
  panel='<h3>Execution · Attempt '+i.attempt+'</h3><p>'+esc(run?.phase||"Ready")+'</p>';
  if(i.blocker)panel+='<div class="pg-alertbox">Decision required<p>Should the migration roll back if the balance check fails?</p>'+btn("resolve","Require rollback","wk-primary")+btn("tab:Properties","Consult Lead","pg-plain")+'</div>';
  else if(i.stage===0)panel+=btn("direct","Assign directly","wk-primary");
  else if(i.stage===1)panel+='<div class="pg-actions">'+(i.stopped?btn("retry","Retry","wk-primary")+btn("fresh","Start fresh","pg-plain"):btn("submit","Submit for review","wk-primary")+btn("block","Escalate")+btn("stop","Stop"))+'</div>';
  else if(i.stage===2)panel+='<div class="pg-actions">'+btn("tab:Evidence","Review changes","wk-primary")+btn("accept","Accept & deliver","",i.failed||i.stale?"disabled":"")+'</div>';
  else panel+=btn("tab:Delivery","Delivery history","pg-plain");
  panel+='<hr><h3>Members</h3><div class="pg-vertical"><div>'+avatar(i.assignee)+' · Implementation</div><div>'+avatar(i.reviewer)+' · Review</div></div>';
 }else if(tab==="Evidence"){
  panel='<h3>Verification</h3><p>'+a.reason+'</p><p>'+a.plan+'</p><div class="pg-panel">'+a.evidence+'<pre>'+esc(run?.commands.map(c=>c.command+" · exit "+c.exitCode).join("\n")||"No results")+'</pre></div>';
  if(i.stage===2)panel+='<div class="pg-actions">'+btn("stale","Change snapshot")+btn("fail","Simulate test failure")+btn("recheck","Run checks","wk-primary")+btn("accept","Accept & deliver","",i.failed||i.stale?"disabled":"")+'</div>';
 }else panel='<h3>Delivery</h3>'+(i.stage!==3?'<p>Director acceptance required.</p>':'<div class="pg-panel"><span class="pg-pass">Core · Draft PR created</span><p>'+(i.delivery==="Partial"?"Web · Push failed":"Web · Draft PR created")+'</p></div>'+(i.delivery==="Partial"?btn("redrive","Retry web only","wk-primary"):'<span class="pg-pass">Completed</span>')+'<p>GitHub owns checks and merge. Agent execution count stays unchanged on delivery retry.</p>');
 const patch=tab==="Evidence"&&i.stage>=2?'<div class="wk-changes-file"><header><span>'+esc(i.path)+'</span>'+btn("comment","Comment")+'</header>'+(i.stale?'<p class="pg-alert">Snapshot changed. Previous approval invalidated.</p>':'<div class="wk-changes-diff"><div class="wk-changes-line del"><span>21</span><span></span><span>− return apply(input)</span></div><div class="wk-changes-line add"><span></span><span>21</span><span>+ return applyOnce(key, input)</span></div></div>')+'</div>':"";
 const supplier=i.provider?'<span class="pg-pill">'+i.provider+' · '+remotes[i.provider].reference+'</span>':"";
 return '<header class="wk-toolbar">'+btn("goto:Working","← Working")+'<span>/</span>'+i.issueKey+' '+supplier+'<div class="wk-spacer"></div>'+btn("edit","Edit local","pg-plain")+'</header><div class="wk-detail"><article class="wk-document"><div class="wk-document-inner"><div class="pg-detail-heading"><span class="pg-pill">'+labels[i.status]+'</span><span class="pg-muted">'+a.risk+' risk</span></div><h1>'+esc(i.title)+'</h1><p class="pg-body">'+esc(i.description)+'</p>'+flow(i)+patch+'<hr><h3>Activity</h3>'+eventList+field("Leave a comment","comment",draft,true)+'<div class="pg-actions">'+btn("post","Add comment","wk-primary")+'</div></div></article><aside class="wk-properties"><div class="wk-activity-tabs wk-detail-tabs" role="tablist">'+panes.map(p=>btn("tab:"+p,p,"",'role="tab" aria-selected="'+(tab===p)+'"')).join("")+'</div>'+panel+'</aside></div>';
}
function remoteView(){
 const r=remotes[provider],local=board.find(i=>i.provider===provider),match=preview&&local&&compareTracker(local,preview,provider),jira=provider==="Jira";
 let body='<h2>'+(local?"Compare with ":"Import from ")+provider+'</h2><p>Mock provider · No external requests</p><div class="pg-actions">'+field(jira?"Jira Cloud issue key":"GitHub issue reference","ref",r.reference)+'<label class="pg-field">Simulate<select id="fault">'+opts(["Normal","Expired token","Rate limited","Not found","Offline",...(jira?["Rich description","No transition"]:["Pull request"])],fault)+'</select></label></div><div class="pg-actions">'+btn("preview","Preview issue","wk-primary")+btn("remoteEdit","Change remote text")+btn("remoteState",r.category==="DONE"?"Reopen remote":"Close remote")+'</div>';
 if(demoError)body+='<div role="alert">'+esc(demoError)+'</div>';
 if(!preview)return body+'<div class="pg-callout">Preview, then import. To test conflict handling, change the remote text after preview and try to import or pull.</div>';
 body+='<div class="wk-sync-preview"><small>'+esc(preview.reference)+' · '+esc(preview.status)+' · '+preview.priority+'</small><strong>'+esc(preview.title)+'</strong><pre>'+esc(preview.description)+'</pre>'+(preview.richText?'<span class="pg-alert">Formatted description protected from replacement</span>':"")+'</div>';
 if(!local)return body+'<div class="pg-actions">'+btn("import","Import issue","wk-primary")+'<span class="pg-muted">Unassigned · '+(preview.category==="DONE"||screen==="Backlog"?"Backlog":"To Do")+' · Isolated worktrees</span></div>';
 body+='<div class="wk-sync-preview"><small>Local · '+local.issueKey+' · '+labels[local.status]+'</small><strong>'+esc(local.title)+'</strong><pre>'+esc(local.description)+'</pre></div><div class="pg-actions">'+btn("open:"+local.id,"Open linked issue","wk-primary");
 if(match.text)body+=btn("pull","Pull text","pg-plain")+btn("push","Push text","pg-plain",match.protectedBody?"disabled":"");
 if(match.status){
  if(match.close)body+=btn("localDone","Review local completion");
  if(match.reopen)body+=btn("reopen","Reopen locally");
  if(jira)body+=match.transitions.length?'<select id="transition"><option value="">Choose transition</option>'+match.transitions.map(t=>'<option value="'+t.id+'">'+t.target+'</option>').join("")+'</select>'+btn("publishStatus","Apply transition"):'<span>No matching transition.</span>';
  else body+=btn("publishStatus","Set GitHub to "+match.target);
 }
 return body+'</div>'+(!match.text&&!match.status?'<span class="pg-pass">Text and status match. Duplicate import prevented.</span>':"");
}
function overlay(){
 const i=item();let label="Create issue",html="";
 const actionBar=(a,l)=>'<footer>'+btn("close","Cancel")+btn(a,l,"wk-primary")+'</footer>';
 if(dialog==="source"){
  html='<nav class="wk-issue-sources">'+["Manual","Jira","GitHub"].map(p=>btn("source:"+p,(p==="Manual"?"+ ":"")+p,"",'aria-pressed="'+(provider===p)+'"')).join("")+'</nav>';
  if(provider==="Manual")html+='<div class="wk-issue-manual"><div class="wk-issue-grid"><article class="wk-issue-editor"><input class="wk-title" id="title" placeholder="Issue title" value="'+esc(form.title)+'"><textarea rows="9" id="description" placeholder="Add description…">'+esc(form.description)+'</textarea></article><aside class="wk-issue-properties"><h3>Properties</h3><p>Unassigned</p><p>Isolated worktrees</p><p>'+ (screen==="Backlog"?"Backlog":"To Do")+'</p></aside></div>'+actionBar("create","Create issue")+'</div>';
  else html+='<div class="wk-sync">'+remoteView()+'</div>';
 }else{
  if(dialog==="edit"){label="Edit local issue";html=field("Title","title",i.title)+field("Description","description",i.description,true)+actionBar("save","Save changes")}
  if(dialog==="assign"){label="Direct assignment";html='<p>No Lead inference. Choose two independent participants.</p>'+["assignee","reviewer"].map(k=>'<label class="pg-field">'+(k==="assignee"?"Developer":"Reviewer")+'<select id="'+k+'">'+opts(names,names.includes(i[k])?i[k]:k==="assignee"?"Mathew":"Linh")+'</select></label>').join("")+actionBar("start","Start mock run")}
  if(dialog==="draft"){label="Chat · "+i.lead;html='<p>Project-scoped draft · No inference</p>'+field("Review before sending","prompt",savedText,true)+actionBar("send","Send to mock Lead")}
  if(dialog==="delivery"){label="Accept & deliver";html='<p>Independent review complete. Authorize draft PRs for two simulated repositories.</p><label class="pg-field">Delivery scenario<select id="outcome"><option>Web push fails</option><option>Both succeed</option></select></label>'+actionBar("authorize","Accept & create drafts")}
  if(dialog==="complete"){label="Review local completion";html='<p>Marking the issue Done does not approve code or start delivery.</p>'+field("Reason","reason","Completed in external tracker")+actionBar("override","Mark Done manually")}
  if(dialog==="syncConfirm"){label="Confirm synchronization";html='<p>'+esc(savedText)+'</p>'+actionBar("apply","Apply")}
  html='<div style="padding:16px;overflow:auto">'+html+'</div>';
 }
 return '<div class="wk-overlay"><section class="wk-modal '+(dialog==="source"?"wk-issue-composer":"")+'" role="dialog" aria-modal="true"><header><strong>Agentic Engineering › '+esc(label)+'</strong>'+btn("close","✕","","aria-label=\"Close\"")+'</header>'+html+'</section></div>';
}
function page(){
 let body="";
 if(screen==="Guide")body='<h1>Review the new workflows</h1><p>Use the examples below or open any card in Working. Only this tab changes. Reset restores the fixtures.</p>'+scenarios.map(([n,t,key],i)=>'<div class="pg-activity"><span class="pg-num">'+n+'</span><div style="flex:1"><strong>'+t+'</strong><p>'+["Import twice, edit locally, pull or push. Try a stale preview.","Change status, select a transition, then try a protected description.","Prepare a scoped draft or assign directly without a Lead.","Resolve a blocker, stop and retry while preserving the issue.","Comment on a file, change the snapshot and recheck it.","Retry only the failed repository.","Find tracked files and inspect revision provenance.","Compare reported, estimated and unmeasured turns."][i]+'</p></div>'+btn("demo:"+key,"Open →","pg-plain")+'</div>').join("");
 if(screen==="Team")body='<h1>Agents</h1>'+team.map(a=>'<div class="pg-activity">'+avatar(a.username)+'<div>'+a.role+' · '+a.model+'<p>'+a.languages.join(", ")+'</p></div></div>').join("")+'<div class="pg-actions">'+btn("demo:lead","Plan a handoff","wk-primary")+'</div>';
 if(screen==="Chat")body='<h1>Issue conversations</h1>'+board.filter(i=>i.stage||i.dispatched).map(i=>'<div class="pg-activity">'+face(i.assignee)+'<div style="flex:1">'+esc(i.title)+'<p>'+esc(i.history.at(-1)[1])+'</p></div>'+btn("open:"+i.id,"Open "+i.issueKey,"pg-plain")+'</div>').join("");
 if(screen==="Workspace"){
  const files=[...new Set(board.map(i=>i.path).concat(["go.mod","frontend/package.json","internal/work/tracker.go","internal/handler/cli/repository.go","api/ledger.proto"]))];
  const filtered=files.filter(f=>f.toLowerCase().includes(query.toLowerCase()));
  body='<h1>Workspace map</h1><p>Mock linked checkout · core · 73b2d6e · tracked files</p>'+field("Search paths","query",query)+'<div class="pg-actions">'+btn("search","Search","wk-primary")+btn("deps","Show manifests")+btn("symbols","Find symbol")+'</div><div class="pg-panel"><pre>'+esc(commands.join("\n")||"antra workspace map AEP --json")+'</pre></div>'+filtered.map(f=>'<div class="pg-activity"><code>'+esc(f)+'</code></div>').join("")+(filtered.length?"":"<p>No matching paths.</p>");
 }
 if(screen==="Usage"){
  const rows=board.filter(i=>i.stage);
  body='<h1>Usage &amp; cost</h1><p>Simulated telemetry only. Missing amounts remain unknown.</p><table><thead><tr><th>Issue</th><th>Turns</th><th>Reported</th><th>Estimated</th><th>Unknown</th></tr></thead><tbody>'+rows.map(i=>{
    const c=costSummary(runOf(i).runs);
    return '<tr><td>'+btn("open:"+i.id,i.issueKey)+'</td><td>'+c.turns+'</td><td>'+(c.reported==null?"—":"$"+c.reported.toFixed(3))+'</td><td>'+(c.estimated==null?"—":"$"+c.estimated.toFixed(3))+'</td><td>'+c.unknown+'</td></tr>';
  }).join("")+'</tbody></table><div class="pg-callout">A cost per accepted outcome requires complete, matched benchmark data. No savings are inferred from this demo.</div>';
 }
 if(screen==="Settings")body='<h1>Playground settings</h1><p>This standalone build uses in-memory fixtures. It has no desktop bindings, credentials, network access or production database.</p>'+field("Issue prefix","prefix",form.prefix||"AEP")+field("Tool notes","notes",form.notes||"No network access")+field("Environment name","environment",form.environment||"Sandbox")+'<div class="pg-actions">'+btn("settings","Save demo settings","wk-primary")+btn("reset","Reset fixtures")+'</div>';
 return '<header class="wk-toolbar"><strong>'+screen+'</strong></header><div class="pg-page">'+body+'</div>';
}
function syncAction(action){
 const r=remotes[provider],i=board.find(x=>x.provider===provider);
 if(!preview||preview.revision!==r.revision||(i&&i.version!==preview.localVersion)){dialog="source";preview=null;demoError="Issue changed since preview. Preview again before applying.";return}
 if(action==="import"){
  if(i){open(i.id);return}
  const x=fixture(33+board.length,preview.title,preview.description,screen==="Backlog"||preview.category==="DONE"?"BACKLOG":"TODO");
  x.assignee=x.reviewer="Unassigned";x.provider=provider;x.history=[["Director","Linked "+r.reference+" · no execution started."]];board.unshift(x);open(x.id);toast("Imported "+x.issueKey);return;
 }
 if(!i)return;
 if(action==="pull"){i.title=r.title;i.description=r.description;i.version++}
 if(action==="push"){if(preview.richText&&i.description!==r.description)return;r.title=i.title;r.description=i.description;r.revision++}
 if(action==="reopen"){i.status="TODO";i.stage=0;i.version++}
 if(action==="publishStatus"){
  const match=compareTracker(i,preview,provider);
  if(provider==="Jira"){
   const t=match.transitions.find(t=>t.id===form.transition);
   if(!t){dialog="source";demoError="Choose an available transition.";return}
   r.status=t.target;r.category=t.category;
  }else{r.status=match.target;r.category=trackerCategory(i.status,provider)}
  r.revision++;
 }
 i.history.push(["Director",action+" · "+r.reference]);open(i.id);toast("Mock sync applied");
}
function render(){root.innerHTML=shell()}
root.addEventListener("input",e=>{
 if(dialog==="source"&&provider==="Manual"&&["title","description"].includes(e.target.id))form[e.target.id]=e.target.value;
 if(e.target.id==="comment")draft=e.target.value;
});
root.addEventListener("change",e=>{
 if(e.target.id==="fault"){fault=e.target.value;preview=null;demoError="";render()}
});
root.addEventListener("click",async e=>{
 const el=e.target.closest("[data-act]");if(!el||el.disabled)return;
 const [act,key]=el.dataset.act.split(":"),i=item();
 if(act==="fullscreen"){try{document.fullscreenElement?await document.exitFullscreen():await document.documentElement.requestFullscreen()}catch{toast("Open the file in a browser window to use full screen.")}}
 if(act==="collapse")hidden=!hidden;
 if(act==="reset"){seed();toast("Fixtures restored")}
 if(act==="goto")scene(key);
 if(act==="demo"){
  if(key==="GitHub"||key==="Jira"){scene("Working");modal(key)}
  else if(key==="lead")open("32");
  else if(key==="blocked")open("30","Execution");
  else if(key==="review")open("29","Evidence");
  else if(key==="delivery")open("28","Delivery");
  else scene(key);
  scenario=key;
 }
 if(act==="new"){form.title=form.description="";modal("Manual")}
 if(act==="source")modal(key);
 if(act==="open")open(key);
 if(act==="close"){dialog="";demoError=""}
 if(act==="tab")tab=key;
 if(act==="edit")dialog="edit";
 if(act==="save"||act==="create"){
   if(!read("title").trim()){document.querySelector("#title").focus();return}
   if(act==="save"){i.title=read("title");i.description=read("description");i.version++;i.history.push(["Director","Updated local text."]);dialog=""}
   else{const x=fixture(33+board.length,read("title"),read("description"),screen==="Backlog"?"BACKLOG":"TODO");x.issueKey=(form.prefix||"AEP")+"-"+x.id;x.assignee=x.reviewer="Unassigned";board.unshift(x);open(x.id)}
 }
 if(act==="settings"){
  if(!/^[A-Z][A-Z0-9]{1,7}$/.test(read("prefix"))){toast("Use 2–8 uppercase letters or digits.")}
  else{for(const k of ["prefix","notes","environment"])form[k]=read(k);toast("Settings saved in this tab")}
 }
 if(act==="preview"){
   const r=remotes[provider];fault=read("fault");preview=null;
   demoError=({"Expired token":"Authentication failed. Check your token.","Rate limited":"Rate limit reached. Wait and retry.","Not found":"Issue missing or inaccessible.",Offline:"Network unavailable. Refresh before retrying.","Pull request":"This reference belongs to a pull request."})[fault]||"";
   if(read("ref").trim().toLowerCase()!==r.reference.toLowerCase())demoError="Use the fixture "+r.reference+" for this offline test.";
   if(!demoError)preview={...r,transitions:fault==="No transition"?[]:r.transitions,richText:fault==="Rich description",localVersion:board.find(x=>x.provider===provider)?.version};
 }
 if(act==="remoteEdit"||act==="remoteState"){
   const r=remotes[provider];r.revision++;
   if(act==="remoteEdit")r.description+=" Updated remotely (v"+r.revision+").";
   else{r.category=r.category==="DONE"?"TODO":"DONE";r.status=provider==="GitHub"?(r.category==="DONE"?"closed":"open"):(r.category==="DONE"?"Done":"To Do")}
   toast("Remote revision changed. Refresh the preview.");
 }
 if(act==="import")syncAction("import");
 if(act==="compare")modal(i.provider);
 if(["push","pull","publishStatus","reopen"].includes(act)){
  form.action=act;form.transition=read("transition");
  savedText={pull:"Replace local title and description?",push:"Replace remote title and description?",publishStatus:"Publish the selected status to "+provider+"?",reopen:"Reopen the local issue in To Do?"}[act];dialog="syncConfirm";
 }
 if(act==="apply")syncAction(form.action);
 if(act==="localDone"){selected=board.find(x=>x.provider===provider).id;dialog="complete"}
 if(act==="override"){i.status="DONE";i.stage=0;i.manual=true;i.history.push(["Director","Completed manually. "+read("reason")]);i.version++;dialog=""}
 if(act==="draft"){
  i.lead=read("lead");savedText=leadDraft(i,runOf(i),assess(i,runOf(i),1),team,board,read("decision"));dialog="draft";
 }
 if(act==="send"){
  i.dispatched=true;i.history.push(["Director",read("prompt").slice(0,125)+"…"]);
  i.history.push([i.lead,i.blocker?"Require a rollback before resuming. The Director decides.":"Recommend Mathew for implementation and Linh for independent review. Verify the affected paths first."]);
  dialog="";tab="Execution";toast("Simulated Lead response added");
 }
 if(act==="direct")dialog="assign";
 if(act==="start"){
   if(read("assignee")===read("reviewer")){toast("Choose a different reviewer.");render();return}
   i.assignee=read("assignee");i.reviewer=read("reviewer");i.stage=1;i.status="IN_PROGRESS";i.version++;i.history.push(["Director","Started an isolated mock run."]);tab="Execution";dialog="";
 }
 if(act==="submit"){i.stage=2;i.status="IN_REVIEW";i.version++;i.history.push([i.reviewer,"Checked the current snapshot. Ready for Director review."]);tab="Evidence"}
 if(act==="block"){i.blocker=true;i.history.push([i.assignee,"Escalated a technical blocker."])}
 if(act==="resolve"){i.blocker=false;i.history.push(["Director","Require rollback. Resume the same attempt."])}
 if(act==="stop"){i.stopped=true;i.history.push(["Director","Stopped the mock run."])}
 if(act==="retry"||act==="fresh"){i.stopped=false;i.attempt++;i.history.push(["Director",act==="retry"?"Retry with retained context.":"Started a fresh session. Prior activity retained."])}
 if(act==="stale")i.stale=true;
 if(act==="fail"){i.stale=false;i.failed=true}
 if(act==="recheck"){i.stale=i.failed=false;i.history.push([i.reviewer,"Rechecked the latest snapshot. Exit 0."])}
 if(act==="comment"){const r=runOf(i).repositories[0];draft+=reviewNote(r,r.files[0]);toast("Snapshot reference added to the comment draft.")}
 if(act==="post"&&read("comment").trim()){i.history.push(["Director",read("comment")]);draft=""}
 if(act==="accept"&&i.stage===2&&!i.stale&&!i.failed)dialog="delivery";
 if(act==="authorize"){i.delivery=read("outcome")==="Both succeed"?"Draft PR":"Partial";i.stage=3;i.status="DONE";i.version++;i.history.push(["Director","Accepted and authorized draft PRs."]);tab="Delivery";dialog=""}
 if(act==="redrive"){i.delivery="Draft PR";i.history.push(["Director","Retried Web only. Agent attempts unchanged."]);toast("Web draft PR created")}
 if(act==="search"||act==="deps"||act==="symbols"){
  query=act==="deps"?"":act==="symbols"?"tracker":read("query").trim();
  commands=[act==="deps"?"antra repo deps AEP 1\ngo.mod · frontend/package.json · api/ledger.proto":act==="symbols"?"antra repo symbol AEP 1 SyncIssue\ninternal/work/tracker.go:21 · heuristic":"antra repo search AEP 1 "+query];
 }
 render();
 if(act==="comment")document.getElementById("comment")?.focus();
});
root.addEventListener("dragstart",e=>{const card=e.target.closest("[data-id]");if(card)e.dataTransfer.setData("text/plain",card.dataset.id)});
root.addEventListener("dragover",e=>e.preventDefault());
root.addEventListener("drop",e=>{
 e.preventDefault();const id=e.dataTransfer.getData("text/plain"),i=board.find(v=>v.id===id),s=e.target.closest("[data-column]")?.dataset.column;
 if(!i||!s)return;
 if(s==="IN_PROGRESS"&&i.status==="TODO"){open(id,"Execution");dialog="assign"}
 else if(s==="DONE"&&i.status!=="DONE"){open(id);dialog="complete"}
 else toast("Use the issue's Execution tab to advance this stage.");
 render();
});
document.addEventListener("fullscreenchange",render);
document.addEventListener("keydown",e=>{if(e.key==="Escape"){if(dialog)dialog="";else if(selected)scene("Working");render()}});
render();
