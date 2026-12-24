import type {ViewContext} from "../view-context";
import {escapeHTML} from "./primitives";
import {agentNames,agentProduct,agentStatus,harnessLabel,harnessReady} from "../services/agent-connection";
import {allExecutions,nativeRuntime} from "../services/issue-runtime";
import {issues} from "../services/work-board";
import {totals,money,tokens} from "../services/usage-totals";
import {chatUsageSummary} from "../services/chat-usage";
import {consoles} from "../services/harness-console";
import {workspaceContext} from "../services/workspace-context";

// The global status bar. Every value comes from state the application already
// read from the backend; nothing is assumed healthy or estimated here.
// syncStatusBar rewrites only the bar, so live updates never re-render a page.

type Tone="ok"|"warn"|"error"|"idle";
const dot=(tone:Tone)=>'<i class="sb-dot" data-tone="'+tone+'" aria-hidden="true"></i>';
const item=(attrs:string,tone:Tone|"",label:string,tip:string,extra="")=>
 '<button type="button" class="sb-item'+extra+'" '+attrs+' title="'+escapeHTML(tip)+'" aria-label="'+escapeHTML(label+". "+tip)+'">'+(tone?dot(tone):"")+'<span>'+escapeHTML(label)+'</span></button>';

function scopeLabel(ctx:ViewContext){
 const filter=ctx.nav.projectFilter;
 return filter==="all"?"all projects":"project "+(ctx.getProject(filter)?.name||filter);
}

function runtimeItem():string{
 if(!nativeRuntime())return '<span class="sb-item sb-static" title="No desktop backend is connected; this browser preview shows no data.">'+dot("idle")+'<span>Browser preview · no runtime</span></span>';
 const states=agentNames.map(name=>({name,label:harnessLabel(name),ready:harnessReady(name),status:agentStatus(name)}));
 const ready=states.filter(s=>s.ready).length;
 const checking=states.some(s=>s.label==="Checking"||s.label==="Not checked");
 const tone:Tone=ready===states.length?"ok":checking&&!ready?"idle":ready?"warn":"error";
 const label=checking&&!ready?"Checking harnesses…":ready+"/"+states.length+" harnesses ready";
 const tip="Native harness availability, as last checked:\n"+states.map(s=>agentProduct(s.name)+": "+s.label+(s.status.version?" · "+s.status.version:"")+(s.status.authentication&&s.status.authentication!=="Unknown"?" · "+s.status.authentication:"")).join("\n")+"\nOpen Agents → Harnesses for diagnostics.";
 return item('data-page="Team" data-page-tab="Harnesses" data-status-runtime',tone,label,tip);
}

function pendingCards():number{
 return agentNames.reduce((n,name)=>n+(consoles[name].running?consoles[name].blocks.filter(b=>(b.kind==="permission"||b.kind==="decision")&&b.status==="pending").length:0),0);
}

function activityItems(ctx:ViewContext):string{
 const filter=ctx.nav.projectFilter;
 const executions=allExecutions().filter(x=>filter==="all"||x.projectId===filter);
 const active=executions.filter(x=>x.active).length;
 const reviews=issues().filter(i=>(filter==="all"||i.project===filter)&&i.status==="IN_REVIEW").length;
 const cards=pendingCards();
 const scope=scopeLabel(ctx);
 let html=item('data-page="Objectives" data-status-executions',active?"ok":"",active+" active "+(active===1?"execution":"executions"),"Issue executions running now in "+scope+". Updates as the runtime reports progress.");
 const waiting=reviews+cards;
 if(waiting){
  const parts=[reviews?reviews+" issue"+(reviews===1?"":"s")+" ready for your acceptance":"",cards?cards+" chat approval"+(cards===1?"":"s")+" or question"+(cards===1?"":"s")+" pending":""].filter(Boolean);
  html+=item('data-page="Overview" data-status-waiting',"warn",waiting+" waiting for you",parts.join("; ")+" ("+scope+" for issues; chat approvals across all projects).");
 }
 return html;
}

function branchItem():string{
 const w=workspaceContext();
 if(!w)return "";
 const where=w.repoName+(w.checkout?" · "+w.checkout:"");
 if(w.error)return item('data-page="Workspace" data-status-branch',"",where+" · branch unavailable","Git status could not be read for "+w.path+": "+w.error);
 if(!w.branch&&!w.detached)return "";
 const branch=w.detached?"detached at "+w.head.slice(0,8):w.branch;
 const time=w.inspectedAt?new Date(w.inspectedAt).toLocaleTimeString():"";
 const tip="Workspace checkout: "+w.path+"\nBranch read from local Git (read-only)"+(time?" at "+time:"")+"."+(w.changes?"\n"+w.changes+" changed file"+(w.changes===1?"":"s")+" in the working tree.":"");
 return item('data-page="Workspace" data-status-branch',"",where+" · "+branch+(w.changes?" · "+w.changes+" changed":""),tip,' sb-branch');
}

function usageItem(ctx:ViewContext):string{
 const filter=ctx.nav.projectFilter;
 const runs=allExecutions().filter(x=>filter==="all"||x.projectId===filter).flatMap(x=>x.runs??[]);
 const sum=totals(runs);
 const chat=chatUsageSummary()?.providers.filter(p=>p.replies>0)??[];
 const chatCost=chat.reduce((n,p)=>n+p.costUsd,0),chatReplies=chat.reduce((n,p)=>n+p.replies,0);
 // Turns that reported neither a cost nor tokens say so, instead of
 // showing "Unavailable" as if it were an amount.
 const label=!runs.length?"No issue usage recorded":sum.cost!=null?"Issue usage "+money(sum.cost):sum.output!=null?"Issue usage · "+tokens(sum.output)+" output tokens":"Issue usage not reported";
 const tip="Provider-reported usage of issue executions in "+scopeLabel(ctx)+": "+sum.runs+" recorded turns"+
  (runs.length?", "+sum.costRuns+" reported a cost (API estimate, not subscription billing); output tokens "+tokens(sum.output)+".":".")+
  (chat.length?"\nDirector Chat, counted separately across all projects: "+chatReplies+" replies"+(chatCost?", "+money(chatCost)+" reported.":"."):"")+
  "\nDetails on Usage & Cost.";
 return item('data-page="Usage &amp; Cost" data-status-usage',"",label,tip);
}

export function statusBarContent(ctx:ViewContext):string{
 return '<div class="sb-group">'+runtimeItem()+activityItems(ctx)+branchItem()+'</div><div class="sb-group sb-right">'+usageItem(ctx)+'</div>';
}

export function renderStatusBar(ctx:ViewContext):string{
 return '<footer class="app-statusbar" aria-label="Application status">'+statusBarContent(ctx)+'</footer>';
}

const shown=new WeakMap<Element,string>();
/** Rewrites the status bar in place when its content changed. */
export function syncStatusBar(root:ParentNode,ctx:ViewContext){
 const bar=root.querySelector(".app-statusbar");
 if(!bar)return;
 const html=statusBarContent(ctx);
 if(shown.get(bar)===html)return;
 shown.set(bar,html);
 bar.innerHTML=html;
}
