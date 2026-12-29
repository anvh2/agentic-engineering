// The Objectives view of Working over a fake ProjectObjectives binding: the list, the one
// decision that waits for the Owner, and the writes, each against exactly what
// was on screen.
import test from "node:test";
import assert from "node:assert/strict";
import {build} from "esbuild";
import {JSDOM} from "jsdom";

const dom=new JSDOM("<!doctype html><div id=root></div>",{pretendToBeVisual:true,url:"https://antra.test"});
const w=dom.window;
Object.assign(globalThis,{window:w,document:w.document,Element:w.Element,HTMLElement:w.HTMLElement,HTMLInputElement:w.HTMLInputElement,HTMLTextAreaElement:w.HTMLTextAreaElement,HTMLSelectElement:w.HTMLSelectElement,HTMLDetailsElement:w.HTMLDetailsElement,CustomEvent:w.CustomEvent});

const plain=value=>JSON.parse(JSON.stringify(value));
const calls=[];
const none={total:0,done:0,reviewed:0,integrated:0,active:0};
const lead={id:41,agent_id:3,project_id:7,title:"# Plan search",agent_name:"Alex",agent_harness:"CLAUDE"};
const make=(id,over={})=>({id,key:"AEP-OBJ-"+id,project_id:7,version:1,title:"Objective "+id,description:"",scope:"",author:"Owner",stage:"DRAFT",orchestration:"IDLE",approval_id:0,change_pending:false,ready:false,plan:"",progress:none,
 created_at:"2026-12-25T10:00:00Z",updated_at:"2026-12-25T10:00:00Z",conversation:{id:0},shared_with:[],documents:[],issues:[],events:[{id:1,kind:"CREATED",author:"Owner",actor:"HUMAN",created_at:"2026-12-25T10:00:00Z",metadata:{}}],blockers:["the objective is not approved"],...over});
const store=new Map();
const put=o=>{store.set(o.id,o);return o;};
let refusal="",leads=[{id:3,name:"Alex",harness:"CLAUDE"}];
const write=(name,change)=>async(...args)=>{calls.push([name,...plain(args)]);if(refusal)throw refusal;return change(...args);};
const evidence=new Map();
w.go={cmd:{ProjectDocuments:{PlanEvidence:async plan=>{const rows=evidence.get(plan);if(rows instanceof Error)throw rows;return rows??null;}},ProjectObjectives:{
 ListObjectives:async project=>project===7?[...store.values()]:[],
 GetObjective:async id=>store.get(id),
 DueFollowUps:async()=>[],
 ObjectiveFollowUp:async id=>({objective_id:id,state:"ON",today:1,cap:12,notes:[]}),
 CreateObjective:write("create",(project,title,description,scope)=>put(make(20,{title,description,scope}))),
 UpdateObjective:write("update",(id,version,title,description,scope)=>put({...store.get(id),version:version+1,title,description,scope})),
 ApproveObjective:write("approve",a=>put({...store.get(a.objective_id),stage:"APPROVED",approval_id:9})),
 AcceptObjective:write("accept",a=>put({...store.get(a.objective_id),stage:"ACCEPTED",ready:false})),
 OrchestrateObjective:write("orchestrate",(id,state)=>put({...store.get(id),orchestration:state})),
 ObjectiveConversationOptions:async()=>({leads,conversations:[lead,{...lead,id:52,title:"",agent_id:4,agent_name:"Rin"}]}),
 SetObjectiveConversation:write("move",(id,version,conversation)=>put({...store.get(id),version:version+1,conversation:{...lead,id:conversation||60}})),
}}};

const {outputFiles:[out]}=await build({stdin:{contents:'export * from "./src/pages/objectives.ts";export {installObjectiveActions} from "./src/components/objective-actions.ts";export {reloadObjectives,subscribeObjectives} from "./src/services/objectives.ts";export {subscribeFollowUps} from "./src/services/follow-ups.ts";',resolveDir:new URL("..",import.meta.url).pathname,loader:"ts"},bundle:true,format:"esm",platform:"browser",write:false,logLevel:"error",loader:{".css":"empty"}});
const {renderObjectives,installObjectivePage,installObjectiveActions,objectivesView,reloadObjectives,subscribeObjectives,subscribeFollowUps}=await import("data:text/javascript;base64,"+Buffer.from(out.text).toString("base64"));

const root=w.document.getElementById("root");
const ctx={state:{projects:[{id:"7",name:"Antra"},{id:"8",name:"Other"}],agentProfiles:{}},nav:{page:"Working",tab:"Objectives",detail:"",projectFilter:"7"}};
const render=()=>{root.innerHTML=renderObjectives(ctx);};
const sent=[];
installObjectivePage(root,ctx,render,(...args)=>sent.push(args));
installObjectiveActions(root,(...args)=>sent.push(args));
subscribeObjectives(render);subscribeFollowUps(render);
const settle=async()=>{for(let i=0;i<10;i++)await new Promise(r=>setTimeout(r,0));};
const $=selector=>root.querySelector(selector);
const count=selector=>root.querySelectorAll(selector).length;
const click=async selector=>{const el=$(selector);assert.ok(Boolean(el),"control exists: "+selector);el.dispatchEvent(new w.MouseEvent("click",{bubbles:true}));await settle();};
const type=(selector,value)=>{const el=$(selector);el.value=value;el.dispatchEvent(new w.Event("input",{bubbles:true}));};
const show=async o=>{put(o);objectivesView.selected=o.id;calls.length=0;sent.length=0;render();reloadObjectives();await settle();return o;};
const decision=()=>$(".objective-decision")?.getAttribute("aria-label")??"";

test("an empty project explains objectives, and creating one opens it",async()=>{
 render();await settle();
 assert.match($(".docs-empty").textContent,/No objectives in Antra/);
 await click(".docs-empty [data-objective-new]");
 await click("[data-objective-save]");
 assert.equal(calls.length,0);
 assert.match($(".docs-notice").textContent,/Give the objective a title/);
 type('[data-objective-draft="title"]',"  Better <search>  ");type('[data-objective-draft="scope"]',"- one index");
 await click("[data-objective-save]");
 assert.deepEqual(calls,[["create",7,"Better <search>","","- one index"]]);
 assert.equal(objectivesView.selected,20);
 assert.equal($(".docs-title").textContent,"Better <search>","shown as text");
 assert.equal($(".docs-prose li").textContent,"one index");
 store.clear();reloadObjectives();await settle();
});

test("a draft without a plan asks the Lead for one, in a conversation it gets when it has none",async()=>{
 await show(make(1));
 assert.equal(decision(),"No plan yet");
 await click("[data-objective-ask]");
 assert.deepEqual(calls,[["move",1,1,0,3]],"the only Lead gets a new conversation");
 assert.equal(sent.length,1);
 assert.deepEqual(sent[0].slice(0,3),["3","7","60"]);
 assert.match(sent[0][3],/antra documents create --type plan --objective AEP-OBJ-1/);

 leads=[...leads,{id:5,name:"Kim",harness:"CODEX"}];
 await show(make(1));
 await click("[data-objective-ask]");
 assert.equal(calls.length+sent.length,0,"with two Leads the Owner chooses");
 assert.ok($('[data-objective-lead="5"]').closest(".docs-sheet>:not(details)"),"the choice is shown where it was asked for");
 await click('[data-objective-lead="5"]');
 assert.deepEqual(calls,[["move",1,1,0,5]]);
 assert.equal(sent.length,1,"and the request goes once there is a conversation");
});

test("an approval names what it covers and is the only decision shown",async()=>{
 await show(make(2,{plan:"AEP-PLAN-2",version:4,scope:"Search only",conversation:lead,documents:[{id:9,key:"AEP-PLAN-2",type:"PLAN",title:"Plan",revision:3,approved_revision:0},{id:10,key:"AEP-DESIGN-1",type:"DESIGN",title:"Design",revision:1,approved_revision:0,supersedes:"AEP-DESIGN-0"}]}));
 assert.equal(decision(),"Awaiting your approval");
 assert.equal(count(".objective-decision"),1);
 assert.match($(".objective-decision").textContent,/Title, description and scope.*AEP-PLAN-2 revision 3.*AEP-DESIGN-1 revision 1.*replaces AEP-DESIGN-0/s);
 assert.equal(count("[data-objective-orchestrate]"),0,"nothing runs before the approval");
 await click("[data-objective-approve]");
 assert.deepEqual(calls,[["approve",{objective_id:2,version:4,documents:[{document_id:9,revision:3},{document_id:10,revision:1}]}]]);
 assert.equal(sent.length,1);
 assert.equal(decision(),"");
});

test("a material change is named against what is approved",async()=>{
 const approval={id:9,metadata:{scope:"Old",documents:[]}};
 await show(make(3,{plan:"P",stage:"IN_PROGRESS",approval_id:9,change_pending:true,scope:"New",approval,documents:[{id:9,key:"AEP-PLAN-2",type:"PLAN",title:"Plan",revision:3,approved_revision:2,material:true},{id:10,key:"AEP-DESIGN-1",type:"DESIGN",title:"D",revision:1,approved_revision:1}]}));
 assert.equal(decision(),"A change awaits your approval");
 assert.match($(".objective-decision").textContent,/The scope, which changed.*\(revision 2 is approved\).*\(unchanged\)/s);
});

test("the acceptance says what is missing, warns of work outside the branch, and covers what was shown",async()=>{
 const issue={id:5,key:"AEP-5",title:"Index",status:"IN_REVIEW",planned:true,reviewed:true,integrated:false,phase:"IN_REVIEW",execution_id:50,review:"r-1",depends_on:[],waiting:[]};
 const base={stage:"DELIVERY_REVIEW",orchestration:"RUNNING",approval_id:9,plan:"P",conversation:lead,progress:{...none,total:1,reviewed:1},issues:[issue,{...issue,id:6,key:"AEP-6",planned:false,execution_id:51}]};
 await show(make(4,{...base,blockers:["it has no delivery report"]}));
 assert.equal(decision(),"Not ready to accept");
 assert.match($(".objective-decision").textContent,/It has no delivery report.*AEP-5 in the target branch/s);
 assert.equal(count("[data-objective-accept]"),0);

 const report={id:12,key:"AEP-REPORT-1",type:"REPORT",title:"Report",revision:2,verdict:"LIMITATIONS"};
 const ready=await show(make(4,{...base,blockers:[],ready:true,documents:[report]}));
 assert.equal(decision(),"Ready for you to accept");
 assert.match($(".objective-decision").textContent,/AEP-REPORT-1 revision 2 says the delivery is ready with known limitations/);
 type("[data-objective-note]","Good ");
 const shown=$("[data-objective-accept]").dataset.objectiveAccept;
 // The report is revised after the screen was drawn; the old button is clicked.
 put({...ready,documents:[{...report,revision:3}]});reloadObjectives();await settle();
 $("[data-objective-accept]").dataset.objectiveAccept=shown;
 await click("[data-objective-accept]");
 assert.equal(calls.length,0,"a newer report is never accepted unseen");
 assert.match($(".docs-notice").textContent,/changed since it was shown/);
 assert.equal($("[data-objective-note]").value,"Good ","the note is kept");
 refusal="conflict: AEP-OBJ-4 cannot be accepted yet";
 await click("[data-objective-accept]");
 assert.match($(".docs-notice").textContent,/Could not accept the objective\. conflict: AEP-OBJ-4/);
 refusal="";
 await click("[data-objective-accept]");
 assert.deepEqual(calls.at(-1),["accept",{objective_id:4,note:"Good",report:{document_id:12,revision:3},issues:[{issue_id:5,execution_id:50,review:"r-1"}]}],"only planned issues are accepted with it");
 assert.equal(count("[data-objective-edit],[data-objective-orchestrate],[data-objective-new-issue],[data-follow-ups]"),0,"an accepted objective is closed");
});

test("the Overview links to its documents, conversation and a new issue of it",async()=>{
 await show(make(6,{stage:"IN_PROGRESS",orchestration:"RUNNING",approval_id:9,plan:"P",conversation:lead,shared_with:["AEP-OBJ-9"],documents:[{id:9,key:"AEP-PLAN-2",type:"PLAN",title:"Plan",revision:3,approved_revision:3}]}));
 const seen=[];
 w.addEventListener("ae:documents-navigate",e=>seen.push(e.detail));
 w.addEventListener("ae:productivity-navigate",e=>seen.push(e.detail));
 await click('[data-objective-document="9"]');
 await click("[data-objective-add-document]");
 await click("[data-objective-chat]");
 await click("[data-objective-new-issue]");
 assert.deepEqual(plain(seen),[{kind:"documents",project:"7",id:9},{kind:"new-document",project:"7",objective:"6",type:"DESIGN"},{kind:"chat",agent:"3",project:"7",conversation:"41"},{kind:"new-issue",project:"7",status:"TODO",objective:"6"}]);
 assert.match(root.textContent,/Its Lead is Alex, in “Plan search”.*shared with AEP-OBJ-9/s);
 assert.match($("[data-follow-ups]").textContent,/Follow-ups on · 1 of 12 today/);
 await click('[data-objective-orchestrate="PAUSED"]');
 assert.deepEqual(calls.at(-1),["orchestrate",6,"PAUSED"]);
 assert.equal($(".docs-chip").textContent,"Paused");
});

test("an edit is against the version shown, survives a refresh, and belongs to one objective",async()=>{
 await show(make(6,{version:7,description:"Why",stage:"IN_PROGRESS",approval_id:9}));
 await click("[data-objective-edit]");
 type('[data-objective-draft="title"]',"New title");
 reloadObjectives();await settle();
 assert.equal($('[data-objective-draft="title"]').value,"New title");
 await click("[data-objective-save]");
 assert.deepEqual(calls,[["update",6,7,"New title","Why",""]]);
 await click("[data-objective-edit]");
 await click('[data-objective-select="1"]');
 assert.equal(objectivesView.mode,"view");
 assert.equal($('[data-objective-select="1"]').getAttribute("aria-current"),"true");
});

test("another project shows only its own objectives",async()=>{
 ctx.nav.projectFilter="8";objectivesView.selected=6;render();await settle();
 assert.equal(count("[data-objective-select]"),0);
 assert.match($(".docs-empty").textContent,/No objectives in Other/);
});

test("the evidence of the plan is shown with who observed it, latest first and as text",async()=>{
 const section=()=>[...root.querySelectorAll(".docs-section")].find(s=>s.querySelector("summary")?.textContent.startsWith("Evidence"));
 const plan=id=>({id,key:"AEP-PLAN-"+id,type:"PLAN",title:"Plan",revision:1,approved_revision:1});
 const record=(number,over)=>({key:"EV-"+number,kind:"CHECK",provenance:"AGENT",recorded_by:"emma",role:"Developer",repository:"api",commit_sha:"0123456789abcdef0123456789abcdef01234567",dirty:false,summary:"go test",detail:{exit_code:0},output:"",created_at:"2026-12-25T10:00:00Z",...over});
 ctx.nav.projectFilter="7";
 await show(make(30));
 assert.equal(section(),undefined,"evidence belongs to a plan");
 await show(make(31,{plan:"AEP-PLAN-61",documents:[plan(61)]}));
 assert.match(section().textContent,/None recorded/);

 evidence.set(61,[record(1,{summary:"go test <b>",output:"FAIL <img src=x>",detail:{exit_code:2},dirty:true}),record(2),
  record(3,{kind:"CI",provenance:"ANTRA",recorded_by:"antra",summary:"PR #7: 4 success, 1 failure, 0 cancelled, 0 skipped, 0 pending",detail:{pr_number:7}})]);
 reloadObjectives();await settle();
 const rows=[...section().querySelectorAll(".objective-evidence")].map(r=>r.textContent);
 assert.equal(rows.length,3);
 assert.match(rows[0],/^CIPR #7: 4 success, 1 failure.*EV-3 · read by Antra · api 01234567/);
 assert.doesNotMatch(rows[0],/Passed|reported/,"the counts are the result of CI");
 assert.match(rows[1],/Passed.*reported by emma \(Developer\)/);
 assert.doesNotMatch(rows[1],/output/,"nothing to open");
 assert.match(rows[2],/go test <b>.*Failed, exit 2.*with uncommitted changes.*output.*FAIL <img src=x>/s);
 assert.equal(section().querySelectorAll("b,img").length,0);

 evidence.set(61,Array.from({length:12},(_,i)=>record(i+1)));
 reloadObjectives();await settle();
 assert.equal(section().querySelectorAll(".objective-evidence").length,10);
 assert.match(section().textContent,/latest 10 of 12.*EV-12/s);
 evidence.set(61,new Error("internal: the evidence could not be read"));
 reloadObjectives();await settle();
 assert.match(section().querySelector("[role=alert]").textContent,/Could not read the evidence\. internal/);
});

test("the list puts what waits for the Owner first and folds what is accepted",async()=>{
 store.clear();
 const p={...none,total:4,done:2};
 put(make(1));put(make(2,{stage:"ACCEPTED"}));put(make(3,{stage:"IN_PROGRESS",approval_id:9,progress:p}));put(make(4,{stage:"DELIVERY_REVIEW",approval_id:9,ready:true}));put(make(5,{plan:"P"}));
 objectivesView.selected=0;reloadObjectives();await settle();render();await settle();
 const listed=()=>[...root.querySelectorAll("[data-objective-select]")].map(b=>Number(b.dataset.objectiveSelect));
 assert.deepEqual(listed(),[4,5,1,3]);
 assert.equal($(".docs-title").textContent,"Objective 4","what waits is opened first");
 assert.deepEqual([...root.querySelectorAll("[data-waiting]")].map(s=>s.textContent),["AEP-OBJ-4 · Ready for you to accept","AEP-OBJ-5 · Awaiting your approval"]);
 assert.equal($("[data-objective-accepted]").getAttribute("aria-expanded"),"false");
 await click("[data-objective-accepted]");
 assert.deepEqual(listed(),[4,5,1,3,2]);
 // The choice stays with the Owner's objective when the order changes.
 put(make(5,{stage:"ACCEPTED"}));put(make(4,{stage:"ACCEPTED"}));reloadObjectives();await settle();
 assert.equal($(".docs-title").textContent,"Objective 4");
});

test("what sets up the agents is folded, and stays as the Owner left it",async()=>{
 await show(make(7,{stage:"IN_PROGRESS",orchestration:"RUNNING",approval_id:9,plan:"P",conversation:lead,description:"Why",documents:[{id:9,key:"AEP-PLAN-2",type:"PLAN",title:"Plan",revision:1,approved_revision:1}]}));
 const fold=name=>$('[data-objective-fold="'+name+'"]');
 assert.deepEqual(["evidence","automation","history"].map(name=>fold(name).open),[false,false,false]);
 for(const setting of ["[data-objective-move]","[data-objective-choose]","[data-follow-ups]",'[data-objective-orchestrate="STOPPED"]'])assert.ok($(setting).closest('[data-objective-fold="automation"]'),setting+" is a setting");
 assert.deepEqual([...root.querySelectorAll(".docs-actions button")].map(b=>b.textContent),["Read the plan","Chat with Lead","Pause","Edit"]);
 const headings=[...root.querySelectorAll(".objective-overview h3")].map(h=>h.firstChild.textContent);
 assert.deepEqual(headings,["Issues","Documents","Description"],"after the approval the work comes first");
 fold("automation").open=true;await settle();
 reloadObjectives();await settle();
 assert.equal(fold("automation").open,true,"a refresh does not close it");
 await show(make(8,{plan:"P",description:"Why"}));
 assert.equal(fold("automation").open,false,"another objective starts folded");
 assert.equal($(".objective-overview h3").textContent,"Description","before the approval the goal comes first");
 await show(make(9,{stage:"IN_PROGRESS",approval_id:9}));
 assert.equal(fold("automation").open,true,"approved work without a Lead needs one");
});
