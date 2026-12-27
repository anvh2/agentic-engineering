// Objectives through the booted app: what waits for the Owner on Overview, the
// Working Board's filter and groups, and an issue's objective.
import test,{after} from "node:test";
import assert from "node:assert/strict";
import {boot,cleanup,defaultBackend,settle} from "./harness/app-harness.mjs";

after(cleanup);
const none={total:0,done:0,reviewed:0,integrated:0,active:0};
const objective=(id,over={})=>({id,key:"ANT-OBJ-"+id,project_id:1,version:1,title:"Goal "+id,description:"",scope:"",author:"Owner",stage:"IN_PROGRESS",orchestration:"RUNNING",approval_id:9,change_pending:false,ready:false,plan:"ANT-PLAN-"+id,progress:none,
 conversation:{id:0},shared_with:[],documents:[],issues:[],events:[],blockers:[],...over});
const objectives=[objective(3),objective(4,{stage:"DRAFT",approval_id:0}),objective(5,{stage:"DELIVERY_REVIEW",ready:true}),objective(6,{stage:"DELIVERY_REVIEW"}),objective(7,{stage:"ACCEPTED"})];
const issue=(id,over={})=>({id,key:"ANT-"+id,project_id:1,title:"Work "+id,description:"",status:"TODO",priority:"NO_PRIORITY",version:1,workspace_policy:"ISOLATED",commit_policy:"NO_COMMITS",assignee_id:7,reviewer_id:8,...over});
const issues=[issue(41,{objective_id:3,approval_id:9,status:"IN_REVIEW"}),issue(42,{objective_id:5}),issue(43,{status:"IN_REVIEW"})];
const calls=[];
let refusal="";
const backend=defaultBackend({IssueRuntime:{
 ListWorkingIssues:async()=>issues.map(i=>({...i})),
 SaveWorkingIssue:async record=>{calls.push(["save",record.objective_id??0]);const saved={...issue(44),...record,id:44,key:"ANT-44"};issues.push(saved);return saved;},
},ProjectObjectives:{
 ListObjectives:async()=>objectives,GetObjective:async id=>objectives.find(o=>o.id===id),
 ObjectiveFollowUp:async id=>({objective_id:id,state:"ON",today:0,cap:12,notes:[]}),
 SetIssueObjective:async(id,to)=>{calls.push(["group",id,to]);if(refusal)throw refusal;issues.find(i=>i.id===id).objective_id=to||undefined;},
}});
const app=await boot(backend);
const all=selector=>[...app.doc.querySelectorAll(selector)];
const one=selector=>{const el=app.doc.querySelector(selector);assert.ok(Boolean(el),"exists: "+selector);return el;};
const click=async el=>{el.click();await settle(30);};
const navigate=async detail=>{app.w.dispatchEvent(new app.w.CustomEvent("ae:productivity-navigate",{detail}));await settle(40);};
const pick=async(el,value)=>{Object.getOwnPropertyDescriptor(app.w.HTMLSelectElement.prototype,"value").set.call(el,value);el.dispatchEvent(new app.w.Event("change",{bubbles:true}));await settle(20);};
const cards=()=>all(".wk-card").map(c=>c.textContent.match(/ANT-\d+/)?.[0]).sort();

test("Overview asks for an approval and an acceptance, not for each reviewed issue of an objective",async()=>{
 await navigate({kind:"page",page:"Overview"});
 const text=one(".ov-attention").textContent;
 assert.match(text,/ANT-OBJ-4 · Awaiting your approval/);
 assert.match(text,/ANT-OBJ-5 · Ready for you to accept/);
 assert.doesNotMatch(text,/ANT-OBJ-[367] ·/,"nothing waits on a running, unready or accepted one");
 assert.match(text,/ANT-43 · Owner review/,"a standalone issue keeps its own acceptance");
 assert.doesNotMatch(text,/ANT-41 · Owner review/);
});

test("the board filters and groups by objective, and a card opens it",async()=>{
 await navigate({kind:"page",page:"Working"});
 assert.deepEqual(cards(),["ANT-41","ANT-42","ANT-43"]);
 await pick(one('[aria-label="Filter by objective"]'),"3");
 assert.deepEqual(cards(),["ANT-41"]);
 await pick(one('[aria-label="Filter by objective"]'),"none");
 assert.deepEqual(cards(),["ANT-43"]);
 await pick(one('[aria-label="Filter by objective"]'),"All");
 await pick(one('[aria-label="Filter by objective"]'),"grouped");
 assert.deepEqual(all("[data-board-group]").map(g=>g.textContent),["ANT-OBJ-5 · Goal 51","ANT-OBJ-3 · Goal 31","No objective1"]);
 assert.deepEqual(cards(),["ANT-41","ANT-42","ANT-43"],"grouping hides nothing");
 await click(one('[data-board-new="TODO"][data-board-objective="3"]'));
 assert.equal(one("#issue-objective").value,"3","a new issue in an objective's column belongs to it");
 await click(one("[data-board-close]"));
 assert.equal(all("[data-board-group]").length,3,"closing it returns to the same board");
 await pick(one('[aria-label="Filter by objective"]'),"All");
 await click(one('[data-objective-ref="3"]'));
 assert.equal(one(".docs-title").textContent,"Goal 3");
});

test("a new issue of an objective is saved with it and returns to it",async()=>{
 await navigate({kind:"new-issue",project:"1",status:"TODO",objective:"3"});
 assert.equal(one("#issue-objective").value,"3");
 const title=one("#issue-title");
 Object.getOwnPropertyDescriptor(Object.getPrototypeOf(title),"value").set.call(title,"Index");
 title.dispatchEvent(new app.w.Event("input",{bubbles:true}));await settle(10);
 await click(one("[data-board-save]"));
 assert.deepEqual(calls.splice(0),[["save",3]]);
 assert.equal(one(".docs-title").textContent,"Goal 3");
 await navigate({kind:"new-issue",project:"1",status:"TODO"});
 assert.equal(one("#issue-objective").value,"","an issue may stand alone");
 await click(one("[data-board-close]"));
 assert.equal(all(".wk-board").length,1);
});

test("changing an issue's objective is stored, and a refusal puts the old one back",async()=>{
 await navigate({kind:"issue",id:"43",project:"1"});
 const change=async value=>{const field=one("#issue-objective");field.value=value;field.dispatchEvent(new app.w.Event("change",{bubbles:true}));await settle(40);};
 await change("3");
 assert.deepEqual(calls.splice(0),[["group",43,3]]);
 assert.equal(one("#issue-objective").value,"3");
 refusal="conflict: ANT-43 is part of the approved work";
 await change("5");
 assert.deepEqual(calls.splice(0),[["group",43,5]]);
 assert.equal(one("#issue-objective").value,"3");
 assert.match(backend.alerts.at(-1),/Could not change the objective.*approved work/);
 assert.equal(all("[data-issue-objective]").length,1);
});

const pressed=()=>one('.desk-work-head [aria-pressed="true"]').textContent;
const rail=page=>one('.app-rail [data-page="'+page+'"]');

test("Objectives is a view of Working, and an issue opened there returns to its objective",async()=>{
 assert.equal(all('.app-rail [data-page="Objectives"]').length,0);
 await navigate({kind:"page",page:"Objectives"});
 assert.equal(rail("Working").getAttribute("aria-current"),"page");
 assert.deepEqual(all("[data-board-view]").map(b=>b.textContent),["List","Board","Backlog","History","Objectives"]);
 assert.equal(pressed(),"Objectives");
 assert.equal(all(".desk-work-head [data-objective-new]").length,1);
 objectives[0].issues=[{id:41,key:"ANT-41",title:"Work 41",status:"IN_REVIEW",planned:true,depends_on:[],waiting:[]}];
 await navigate({kind:"objective",project:"1",id:"3"});
 await click(one('[data-objective-select="4"]'));
 await click(one('[data-objective-select="3"]'));
 assert.equal(one(".docs-title").textContent,"Goal 3");
 await navigate({kind:"issue",id:"41",project:"1"});
 assert.equal(one("#issue-title").value,"Work 41");
 assert.equal(all(".desk-work-head").length,0,"an issue has the page for itself");
 await click(one("[data-board-close]"));
 assert.equal(one(".docs-title").textContent,"Goal 3");
});

test("the sidebar returns to the view Working was left in; an issue view keeps its filter",async()=>{
 await click(rail("Chat"));await click(rail("Working"));
 assert.equal(pressed(),"Objectives");
 await click(one('[data-board-view="List"]'));
 await pick(one('[aria-label="Filter by objective"]'),"3");
 const listed=()=>all(".desk-issue-title").map(b=>b.textContent);
 const before=listed();
 assert.ok(before.includes("Work 41")&&!before.includes("Work 42"));
 await click(one(".desk-issue-title"));
 await click(one("[data-board-close]"));
 assert.equal(pressed(),"List");
 assert.deepEqual(listed(),before);
 await click(one("[data-board-clear]"));
 assert.ok(listed().includes("Work 42"));
});
