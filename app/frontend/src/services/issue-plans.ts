// The plan each issue of a project was created from, for the plan reference
// on Working Board cards and in Issue Details. Read once per project and
// again when a document changes; nothing here is stored twice.
import {IssuePlans} from "../wailsjs/go/cmd/ProjectDocuments";
import type {document} from "../wailsjs/go/models";
import {EventsOn} from "../wailsjs/runtime/runtime";

export type IssuePlan=document.IssuePlan;

const hasBackend=()=>Boolean((window as unknown as {go?:{cmd?:{ProjectDocuments?:unknown}}}).go?.cmd?.ProjectDocuments);
const byProject=new Map<string,Map<string,IssuePlan>>();
const loading=new Set<string>();
const listeners=new Set<()=>void>();
let version=0;
const changed=()=>{version++;listeners.forEach(listener=>listener());};

export function subscribeIssuePlans(listener:()=>void){listeners.add(listener);return()=>{listeners.delete(listener)};}
export const issuePlansVersion=()=>version;

function load(project:string){
 if(loading.has(project)||!/^\d+$/.test(project)||!hasBackend())return;
 loading.add(project);
 IssuePlans(Number(project)).then(rows=>{byProject.set(project,new Map((rows??[]).map(row=>[String(row.issue_id),row])));changed();}).catch(()=>{}).finally(()=>loading.delete(project));
}

/** issuePlan is the plan an issue belongs to, or undefined; the first call
 * for a project starts reading it. */
export function issuePlan(project:string,issueID:string):IssuePlan|undefined{
 const plans=byProject.get(project);
 if(!plans){load(project);return undefined;}
 return plans.get(issueID);
}

let watching=false;
/** watchIssuePlans reads the loaded projects again after a document change. */
export function watchIssuePlans(){
 if(watching||!hasBackend())return;
 watching=true;
 EventsOn("project-documents",()=>{for(const project of byProject.keys())load(project);});
}
